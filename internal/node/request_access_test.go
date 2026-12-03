package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOutcomeRecoveryUsesCurrentAccessAndSecretFreeScope(t *testing.T) {
	t.Parallel()
	node := nodeFixture(t)
	ctx := t.Context()
	caller := protocol.NodeID{91}
	var user protocol.User
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairLinkPeer(ctx, db, caller, link.DirectionController); err != nil {
			return err
		}
		var err error
		user, err = store.CallerUser(ctx, db, node.ID(), caller)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	owned := store.WithUser(ctx, user)
	secret := "scope-secret-canary"
	request := protocol.NewRequest(node.ID(), secretCommands(secret)["save_provider"])
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	result := link.Response{Output: protocol.Output{Kind: "power_settings", Data: protocol.PowerSettings{}}}
	if err := node.profile.Store.Node.Write(owned, func(db *sql.Conn) error {
		if _, err := admission.Admit(owned, db, caller, request, encoded); err != nil {
			return err
		}
		return admission.Complete(owned, db, caller, request.ID, result)
	}); err != nil {
		t.Fatal(err)
	}
	var target protocol.User
	if err := node.profile.Store.Node.Write(owned, func(db *sql.Conn) error {
		var body, scope []byte
		if err := db.QueryRowContext(ctx, "SELECT body,scope FROM requests WHERE caller=?1 AND id=?2", caller[:], request.ID.String()).Scan(&body, &scope); err != nil {
			return err
		}
		if bytes.Contains(body, []byte(secret)) || bytes.Contains(scope, []byte(secret)) {
			return fmt.Errorf("ledger retained authored configuration")
		}
		var captured admission.Scope
		if err := json.Unmarshal(scope, &captured); err != nil {
			return err
		}
		if captured.User == nil || *captured.User != user.ID || captured.Kind != "save_provider" {
			return fmt.Errorf("missing recovery principal: %+v", captured)
		}
		original, err := admission.Inspect(owned, db, caller, request.ID, admission.Digest(encoded))
		if err != nil {
			return err
		}
		check := func(ctx context.Context, allowed bool) error {
			value, err := node.inspectOutcomeAccess(ctx, db, caller, request.ID, original)
			if err != nil {
				return err
			}
			body, _ := json.Marshal(value)
			var decoded protocol.RequestOutcome
			if err := json.Unmarshal(body, &decoded); err != nil {
				return err
			}
			outcome := decoded.Data.(*protocol.Result[protocol.Output, protocol.Fault])
			if decoded.Kind != "completed" || (outcome.Err == nil) != allowed {
				return fmt.Errorf("recovery allowed=%v: %s", allowed, body)
			}
			if !allowed && outcome.Err.Code != protocol.ErrorCodePermissionDenied {
				return outcome.Err
			}
			return nil
		}
		if err := check(owned, true); err != nil {
			return err
		}
		target, err = store.CreateUser(ctx, db, "Surviving user")
		if err != nil {
			return err
		}
		return check(store.WithUser(ctx, target), false)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCapturedCallbackSurvivesDeviceRevocation(t *testing.T) {
	t.Parallel()
	node := nodeFixture(t)
	ctx := t.Context()
	caller := protocol.NodeID{92}
	var user protocol.User
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairLinkPeer(ctx, db, caller, link.DirectionController); err != nil {
			return err
		}
		var err error
		user, err = store.CallerUser(ctx, db, node.ID(), caller)
		if err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	config := sessionConfigFixtureFor(t, node, caller)
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		return store.SetLinkTrust(ctx, db, caller, false)
	}); err != nil {
		t.Fatal(err)
	}
	owned := store.WithCapturedUser(store.WithUser(ctx, user), user.ID)
	request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Config: &config}})
	if _, err := node.Dispatch(owned, caller, request); err == nil {
		t.Fatal("public dispatch accepted a revoked caller carrying an old context")
	}
	accepted, err := node.dispatchCaptured(owned, caller, request)
	if err != nil {
		t.Fatal(err)
	}
	result := <-accepted.Completion
	if result.Fault != nil {
		t.Fatal(result.Fault)
	}
	session := result.Output.Data.(protocol.Session)
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var owner string
		if err := db.QueryRowContext(ctx, "SELECT owner FROM sessions WHERE id=?1", session.ID.String()).Scan(&owner); err != nil {
			return err
		}
		if owner != user.ID.String() {
			return fmt.Errorf("callback became the local user's session")
		}
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM requests WHERE caller=?1 AND id=?2", caller[:], request.ID.String()).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("callback lost its original caller ledger identity")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTransferRetainsDeletedWorktreeScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edge uint32
	}{{"original", 0}, {"thumbnail", 64}} {
		t.Run(tc.name, func(t *testing.T) {
			node := nodeFixture(t)
			draft := protocol.DefaultProjectsDraft()
			draft.Name, draft.Path, draft.Source = "Stream project", t.TempDir(), protocol.ProjectsSource{Kind: "local"}
			commandFixture(t, node, protocol.Command{Kind: "create_project", Data: draft})
			worktree := snapshotFixture(t, node).Worktrees[0]
			var source bytes.Buffer
			if err := png.Encode(&source, image.NewRGBA(image.Rect(0, 0, 200, 100))); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(worktree.Path, "data.png"), source.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			download := commandFixture(t, node, protocol.Command{Kind: "download_file", Data: protocol.CommandDownloadFilePayload{Worktree: worktree.ID, Path: "data.png", ThumbnailEdge: tc.edge}}).Data.(protocol.FileDownload)
			if (download.Thumbnail != nil) != (tc.edge != 0) {
				t.Fatalf("download mode changed: %+v", download)
			}
			stream, err := node.Open(t.Context(), node.ID(), download.Stream)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			if err := node.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
				_, err := db.ExecContext(t.Context(), "DELETE FROM worktrees WHERE id=?1", worktree.ID.String())
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := stream.Read(make([]byte, 1)); err == nil {
				t.Fatal("deleted workspace transfer became an unscoped device stream")
			}
		})
	}
}

func TestUnscopedTerminalOutcomeInspection(t *testing.T) {
	t.Parallel()
	node := moduleFixtureNode(t, "terminal")
	ctx := t.Context()
	caller := protocol.NodeID{93}
	var adminUser, memberUser protocol.User
	termID := protocol.NewTerminalID()
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairLinkPeer(ctx, db, caller, link.DirectionController); err != nil {
			return err
		}
		var err error
		adminUser, err = store.CallerUser(ctx, db, node.ID(), caller)
		if err != nil {
			return err
		}
		memberUser, err = store.CreateUser(ctx, db, "Non-admin user")
		if err != nil {
			return err
		}
		termInfo := protocol.DefaultTerminalInfo()
		termInfo.ID = termID
		termInfo.Status = protocol.TerminalStatus{Kind: "running"}
		termBody, err := json.Marshal(termInfo)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "INSERT INTO terminals (id,worktree,owner,body) VALUES (?1,NULL,?2,?3)", termID.String(), adminUser.ID.String(), termBody)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	adminCtx := store.WithUser(ctx, adminUser)
	memberCtx := store.WithUser(ctx, memberUser)

	checkOutcome := func(db *sql.Conn, checkCtx context.Context, request protocol.Request, original protocol.RequestOutcome, allowed bool) error {
		value, err := node.inspectOutcomeAccess(checkCtx, db, caller, request.ID, original)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(value)
		var decoded protocol.RequestOutcome
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return err
		}
		outcome := decoded.Data.(*protocol.Result[protocol.Output, protocol.Fault])
		if decoded.Kind != "completed" || (outcome.Err == nil) != allowed {
			return fmt.Errorf("allowed=%v got %s", allowed, raw)
		}
		if !allowed && outcome.Err.Code != protocol.ErrorCodePermissionDenied {
			return outcome.Err
		}
		return nil
	}

	// 1. Unscoped create_terminal: records AdminOnly=true, omits zero worktree,
	// allows inspecting by owning admin, denies when admin privilege is removed.
	launch := protocol.DefaultTerminalLaunch()
	launch.Viewport = protocol.TerminalViewport{Columns: 80, Rows: 24}
	launch.Appearance = protocol.TerminalAppearance{ColorScheme: protocol.TerminalColorSchemeDark}
	createReq := protocol.NewRequest(node.ID(), protocol.Command{Kind: "create_terminal", Data: &launch})
	createEncoded, err := json.Marshal(createReq)
	if err != nil {
		t.Fatal(err)
	}
	termInfo := protocol.DefaultTerminalInfo()
	termInfo.ID = termID
	termInfo.Status = protocol.TerminalStatus{Kind: "running"}
	createResult := link.Response{Output: protocol.Output{Kind: "terminal", Data: termInfo}}
	if err := node.profile.Store.Node.Write(adminCtx, func(db *sql.Conn) error {
		if _, err := admission.Admit(adminCtx, db, caller, createReq, createEncoded); err != nil {
			return err
		}
		if err := admission.Complete(adminCtx, db, caller, createReq.ID, createResult); err != nil {
			return err
		}
		var scopeBytes []byte
		if err := db.QueryRowContext(ctx, "SELECT scope FROM requests WHERE caller=?1 AND id=?2", caller[:], createReq.ID.String()).Scan(&scopeBytes); err != nil {
			return err
		}
		var captured admission.Scope
		if err := json.Unmarshal(scopeBytes, &captured); err != nil {
			return err
		}
		if !captured.AdminOnly || len(captured.Resources) != 0 {
			return fmt.Errorf("unexpected create_terminal scope: %+v", captured)
		}
		original, err := admission.Inspect(adminCtx, db, caller, createReq.ID, admission.Digest(createEncoded))
		if err != nil {
			return err
		}
		if err := checkOutcome(db, adminCtx, createReq, original, true); err != nil {
			return fmt.Errorf("admin inspect create_terminal: %w", err)
		}
		if err := checkOutcome(db, memberCtx, createReq, original, false); err != nil {
			return fmt.Errorf("other user inspect create_terminal: %w", err)
		}
		if _, err := db.ExecContext(ctx, "UPDATE users SET administrator=0 WHERE id=?1", adminUser.ID.String()); err != nil {
			return err
		}
		if err := checkOutcome(db, adminCtx, createReq, original, false); err != nil {
			return fmt.Errorf("demoted user inspect create_terminal: %w", err)
		}
		// Verify scope.AdminOnly still enforces admin check when body is redacted.
		if _, err := db.ExecContext(ctx, "UPDATE requests SET body='' WHERE caller=?1 AND id=?2", caller[:], createReq.ID.String()); err != nil {
			return err
		}
		if err := checkOutcome(db, adminCtx, createReq, original, false); err != nil {
			return fmt.Errorf("demoted user inspect redacted create_terminal: %w", err)
		}
		if _, err := db.ExecContext(ctx, "UPDATE users SET administrator=1 WHERE id=?1", adminUser.ID.String()); err != nil {
			return err
		}
		if err := checkOutcome(db, adminCtx, createReq, original, true); err != nil {
			return fmt.Errorf("admin inspect redacted create_terminal: %w", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Unscoped close_terminal: omits zero worktree, keeps terminal resource,
	// allows owning user and denies other users.
	closePayload := protocol.CommandCloseTerminalPayload{Terminal: termID}
	closeReq := protocol.NewRequest(node.ID(), protocol.Command{Kind: "close_terminal", Data: &closePayload})
	closeEncoded, err := json.Marshal(closeReq)
	if err != nil {
		t.Fatal(err)
	}
	closeResult := link.Response{Output: protocol.Output{Kind: "terminal", Data: termInfo}}
	if err := node.profile.Store.Node.Write(adminCtx, func(db *sql.Conn) error {
		if _, err := admission.Admit(adminCtx, db, caller, closeReq, closeEncoded); err != nil {
			return err
		}
		if err := admission.Complete(adminCtx, db, caller, closeReq.ID, closeResult); err != nil {
			return err
		}
		var scopeBytes []byte
		if err := db.QueryRowContext(ctx, "SELECT scope FROM requests WHERE caller=?1 AND id=?2", caller[:], closeReq.ID.String()).Scan(&scopeBytes); err != nil {
			return err
		}
		var captured admission.Scope
		if err := json.Unmarshal(scopeBytes, &captured); err != nil {
			return err
		}
		if captured.AdminOnly || len(captured.Resources) != 1 || captured.Resources[0] != (admission.Resource{Kind: "terminal", ID: termID.String()}) {
			return fmt.Errorf("unexpected close_terminal scope: %+v", captured)
		}
		closeOriginal, err := admission.Inspect(adminCtx, db, caller, closeReq.ID, admission.Digest(closeEncoded))
		if err != nil {
			return err
		}
		if err := checkOutcome(db, adminCtx, closeReq, closeOriginal, true); err != nil {
			return fmt.Errorf("owner inspect close_terminal: %w", err)
		}
		if err := checkOutcome(db, memberCtx, closeReq, closeOriginal, false); err != nil {
			return fmt.Errorf("other user inspect close_terminal: %w", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
