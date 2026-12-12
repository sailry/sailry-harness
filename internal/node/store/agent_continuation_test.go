package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginContinuationAdmission(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"direct", "long task", "transaction", "changed private revision", "disabled owner", "undeclared action", "restart", "disabled while running", "replaced while running", "removed while running"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			storage, node, session, previous, now := agentHistoryFixture(t, protocol.WorkModeCode)
			ctx := t.Context()
			err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				record := canonical.NewRecord(previous, "message", ptr(canonical.NewMessage(canonical.User, canonical.Text(0, "Recorded request"))), now)
				record.Provenance.Author = "user"
				if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
					return err
				}
				if _, _, err := FinishTurn(ctx, db, previous, protocol.ConversationStatusCompleted, nil, now); err != nil {
					return err
				}
				if scenario == "long task" {
					body, err := encode(protocol.ConversationInput{Text: "Recorded request", LongTask: true})
					if err != nil {
						return err
					}
					if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET input=?2 WHERE turn=?1", previous.String(), body); err != nil {
						return err
					}
				}
				info := pluginTestInfo("continuation-fixture", 'c')
				extension := protocol.DefaultPluginExtension()
				extension.ApiVersion = "v1"
				extension.Actions = []protocol.PluginAction{protocol.PluginActionControlConversation}
				extension.ContinuationMarker = &protocol.PluginDesktopNavigation{Label: "Continue goal"}
				if scenario == "undeclared action" {
					extension.Actions = nil
				}
				info.Extension = &extension
				info, err := InstallPlugin(ctx, db, info, 0, true)
				if err != nil {
					return err
				}
				scope := protocol.DefaultPluginContext()
				scope.Package, scope.Session, scope.Worktree = plugins.PackageReference(info), &session.ID, &session.Worktree
				value, err := WritePluginValue(ctx, db, scope.Package, "run/state", json.RawMessage(`{"active":true}`), 0, nil)
				if err != nil {
					return err
				}
				input := protocol.CommandContinueTurnPayload{Session: session.ID, After: &previous, Message: protocol.ConversationInput{Text: "Continue the requested work"}, Key: "run/state", ExpectedRevision: value.Revision, Scope: protocol.PluginStorageScopeNode}
				request := protocol.NewRequest(node, protocol.Command{Kind: "continue_turn", Data: &input})
				request.Plugin = &scope
				if scenario == "transaction" {
					request.Command = protocol.Command{Kind: "plugin_transaction", Data: &protocol.CommandPluginTransactionPayload{Operations: []protocol.PluginTransactionOperation{{
						Kind: "continue", Data: protocol.PluginTransactionOperationContinuePayload{Session: input.Session, After: input.After, Message: input.Message, Key: input.Key, ExpectedRevision: input.ExpectedRevision, Scope: input.Scope},
					}}}}
				}
				body, err := encode(request)
				if err != nil {
					return err
				}
				if _, err = db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'admitted')", node[:], request.ID.String(), body); err != nil {
					return err
				}
				var output protocol.Output
				if scenario == "transaction" {
					output, _, err = ExecutePluginStorageCommand(ctx, db, node, storage.Profile, node, request)
				} else {
					output, _, err = ExecuteBackgroundCommand(ctx, db, node, node, request, now)
				}
				if scenario == "long task" {
					if !providerFixtureFault(err, protocol.ErrorCodeConflict) {
						return fmt.Errorf("plugin reopened a settled long task: %v", err)
					}
					return nil
				}
				if scenario == "undeclared action" {
					if !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
						return fmt.Errorf("undeclared continuation reached admission: %v", err)
					}
					return nil
				}
				if err != nil {
					return err
				}
				if scenario == "transaction" {
					results, ok := output.Data.([]protocol.Output)
					if !ok || len(results) != 1 {
						return errors.New("transaction lost its continuation output")
					}
					output = results[0]
				}
				queued, ok := output.Data.(protocol.QueuedTurn)
				if output.Kind != "queued_turn" || !ok {
					return errors.New("continuation bypassed the ordinary queued-turn output")
				}
				run, err := ReadAgentRun(ctx, db, queued.ID)
				if err != nil || run.Continuation == nil || run.Continuation.Package != scope.Package || run.Continuation.Marker == nil || run.Continuation.Marker.Label != "Continue goal" {
					return fmt.Errorf("continuation lost captured provenance: %v", err)
				}
				switch scenario {
				case "changed private revision":
					_, err = WritePluginValue(ctx, db, scope.Package, input.Key, json.RawMessage(`{"active":false}`), value.Revision, nil)
				case "disabled owner":
					_, err = SetPluginEnabled(ctx, db, info.Summary.Name, info.Summary.Revision, false)
				case "restart":
					_, err = RecoverRuns(ctx, db, now)
				}
				if err != nil {
					return err
				}
				invocation, _, err := ClaimNext(ctx, db, now)
				if err != nil {
					return err
				}
				if stopped, running := map[string]func() error{
					"disabled while running": func() error {
						_, err := SetPluginEnabled(ctx, db, info.Summary.Name, info.Summary.Revision, false)
						return err
					},
					"replaced while running": func() error {
						_, err := InstallPlugin(ctx, db, pluginTestInfo("continuation-fixture", 'd'), info.Summary.Revision, true)
						return err
					},
					"removed while running": func() error {
						_, err := RemovePlugin(ctx, db, info.Summary.Name, info.Summary.Revision)
						return err
					},
				}[scenario]; running {
					if invocation == nil || invocation.Run.Turn != queued.ID {
						return errors.New("continuation was not claimed")
					}
					if err := stopped(); err != nil {
						return err
					}
					if scenario == "replaced while running" {
						if run, err = ReadAgentRun(ctx, db, queued.ID); err != nil || run.Status != protocol.ConversationStatusRunning || run.Continuation == nil || run.Continuation.Package != scope.Package {
							return fmt.Errorf("replacement changed admitted automatic input: %v", err)
						}
						captured, err := ReadPluginVersion(ctx, db, scope.Package)
						if err != nil || captured.Summary.Digest != scope.Package.Digest {
							return fmt.Errorf("replacement lost captured package: %v", err)
						}
						return nil
					}
					if run, err = ReadAgentRun(ctx, db, queued.ID); err != nil || run.Status != protocol.ConversationStatusStopping {
						return fmt.Errorf("a running automatic turn outlived its package: %s %v", run.Status, err)
					}
					return nil
				}
				if scenario == "direct" || scenario == "transaction" {
					if invocation == nil || invocation.Run.Turn != queued.ID || invocation.Message.Text != input.Message.Text || invocation.Run.Continuation == nil {
						return errors.New("continuation was not claimed as ordinary frozen input")
					}
				} else if invocation != nil {
					return errors.New("invalidated automatic input was executed")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestPluginTransactionDisabled holds the settings view of a disabled package
// to the operations it may send directly.
func TestPluginTransactionDisabled(t *testing.T) {
	t.Parallel()
	profile, node, storage := schemaFixture(t)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		info := pluginTestInfo("disabled-fixture", 'd')
		extension := protocol.DefaultPluginExtension()
		extension.ApiVersion = "v1"
		extension.Actions = []protocol.PluginAction{protocol.PluginActionDispatch}
		extension.SettingsPage = new(protocol.DefaultPluginDesktopSettings())
		info.Extension = &extension
		info, err := InstallPlugin(ctx, db, info, 0, false)
		if err != nil {
			return err
		}
		scope := protocol.DefaultPluginContext()
		scope.Package, scope.Surface = plugins.PackageReference(info), protocol.PluginDesktopSurface{Kind: "settings"}
		request := protocol.NewRequest(node, protocol.Command{Kind: "plugin_transaction", Data: &protocol.CommandPluginTransactionPayload{Operations: []protocol.PluginTransactionOperation{{
			Kind: "dispatch", Data: protocol.DispatchCommand{Kind: "list_handlers"},
		}}}})
		request.Plugin = &scope
		_, _, err = ExecutePluginStorageCommand(ctx, db, node, profile, node, request)
		var failure *protocol.Fault
		if !errors.As(err, &failure) || failure.Code != protocol.ErrorCodeNotConfigured || failure.Message != "plugin is disabled" {
			return fmt.Errorf("a disabled package dispatched through a transaction: %v", err)
		}
		if _, err = SetPluginEnabled(ctx, db, info.Summary.Name, info.Summary.Revision, true); err != nil {
			return err
		}
		if _, _, err = ExecutePluginStorageCommand(ctx, db, node, profile, node, request); err != nil {
			return fmt.Errorf("an enabled package could not dispatch: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestPluginTransactionSubmit keeps admitted messages and attributes each
// segment of conversation storage to its own turn, even though the ledger
// describes the transaction only by its digest.
func TestPluginTransactionSubmit(t *testing.T) {
	t.Parallel()
	storage, node, first, previous, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if err := queueFixtureInput(ctx, db, first.ID, previous, now); err != nil {
			return err
		}
		if _, _, err := FinishTurn(ctx, db, previous, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		output, _, err := createSession(ctx, db, node, storage.Profile, protocol.CommandCreateSessionPayload{Config: &first.Config})
		if err != nil {
			return err
		}
		session := output.Data.(protocol.Session)
		info := pluginTestInfo("submit-fixture", 'e')
		extension := protocol.DefaultPluginExtension()
		extension.ApiVersion = "v1"
		extension.Actions = []protocol.PluginAction{protocol.PluginActionControlConversation, protocol.PluginActionWriteStorage}
		info.Extension = &extension
		info, err = InstallPlugin(ctx, db, info, 0, true)
		if err != nil {
			return err
		}
		scope := protocol.DefaultPluginContext()
		scope.Package, scope.Session, scope.Worktree = plugins.PackageReference(info), &session.ID, &session.Worktree
		write := func(key string) protocol.PluginTransactionOperation {
			return protocol.PluginTransactionOperation{Kind: "conversation_write", Data: protocol.PluginTransactionOperationConversationWritePayload{Key: key, Value: json.RawMessage("true")}}
		}
		submit := func(text string) protocol.PluginTransactionOperation {
			return protocol.PluginTransactionOperation{Kind: "submit", Data: protocol.PluginTransactionOperationSubmitPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: protocol.ConversationInput{Text: text}}}
		}
		request := protocol.NewRequest(node, protocol.Command{Kind: "plugin_transaction", Data: &protocol.CommandPluginTransactionPayload{Operations: []protocol.PluginTransactionOperation{
			write("first"), submit("Submitted by a package"), write("second"), submit("Next package input"), write("trailing"),
		}}})
		request.Plugin = &scope
		// The ledger stores this command as a digest, not as JSON.
		if _, err = db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'admitted')", node[:], request.ID.String(), []byte("credential-v1:"+strings.Repeat("0", 64))); err != nil {
			return err
		}
		if _, _, err = ExecutePluginStorageCommand(ctx, db, node, storage.Profile, node, request); err != nil {
			return fmt.Errorf("a transaction could not submit a turn: %w", err)
		}
		queue, err := ReadQueue(ctx, db, session.ID)
		if err != nil || len(queue.Items) != 2 || queue.Items[0].Preview != "Submitted by a package" || queue.Items[1].Preview != "Next package input" {
			return fmt.Errorf("queued input = %+v: %v", queue.Items, err)
		}
		for _, anchor := range []struct {
			key  string
			turn protocol.TurnID
		}{{"first", queue.Items[0].Turn}, {"second", queue.Items[1].Turn}, {"trailing", queue.Items[1].Turn}} {
			var turn string
			err := db.QueryRowContext(ctx, "SELECT h.turn FROM plugin_conversation_history h JOIN plugin_conversation_records r ON r.sequence=h.record WHERE h.session=?1 AND r.key=?2", session.ID.String(), anchor.key).Scan(&turn)
			if err != nil || turn != anchor.turn.String() {
				return fmt.Errorf("storage %s anchored at %s, want %s: %v", anchor.key, turn, anchor.turn.String(), err)
			}
		}
		invocation, _, err := ClaimNext(ctx, db, now)
		if err != nil || invocation == nil || invocation.Session.ID != session.ID || invocation.Message.Text != "Submitted by a package" {
			return fmt.Errorf("the submitted turn did not start with its message: %v", err)
		}
		if title, err := activityTitle(ctx, db, session.ID); err != nil || title != "Submitted by a package" {
			return fmt.Errorf("session title = %q: %v", title, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
