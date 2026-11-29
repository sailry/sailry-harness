package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStandingApprovalsUIOnlySecurityBoundary(t *testing.T) {
	t.Parallel()
	node := nodeFixture(t)
	ctx := t.Context()

	// Add a non-local paired controller user.
	remotePeer := protocol.NodeID{42}
	var remoteUser protocol.User
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairLinkPeer(ctx, db, remotePeer, link.DirectionController); err != nil {
			return err
		}
		user, err := store.CreateUser(ctx, db, "Remote user")
		if err != nil {
			return err
		}
		remoteUser = user
		_, err = db.ExecContext(ctx, "UPDATE link_peers SET user=?1 WHERE identity=?2", user.ID.String(), remotePeer[:])
		return err
	}); err != nil {
		t.Fatal(err)
	}

	projectDraft := protocol.DefaultProjectsDraft()
	projectDraft.Name, projectDraft.Path = "Secured Project", t.TempDir()
	projectDraft.Source = protocol.ProjectsSource{Kind: "local"}
	proj := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: projectDraft}).Data.(protocol.Project)

	createCmd := protocol.Command{
		Kind: "create_standing_approval",
		Data: protocol.StandingApprovalDraft{
			Module:    "assistant",
			Operation: protocol.ToolOperationStartProjectTask,
			Scope:     protocol.StandingApprovalScope{Project: &proj.ID},
		},
	}

	// 1. Local UI caller succeeds.
	created := commandFixture(t, node, createCmd).Data.(protocol.StandingApproval)
	if created.Module != "assistant" || created.Operation != protocol.ToolOperationStartProjectTask {
		t.Fatalf("unexpected created grant: %+v", created)
	}
	revokeCmd := protocol.Command{
		Kind: "revoke_standing_approval",
		Data: protocol.CommandRevokeStandingApprovalPayload{ID: created.ID, ExpectedRevision: created.Revision},
	}
	listCmd := protocol.Command{
		Kind: "list_standing_approvals",
		Data: protocol.CommandListStandingApprovalsPayload{IncludeHistory: true},
	}

	// 2. Plugin callers (request.Plugin != nil) MUST be denied for create, revoke, and list.
	for _, cmd := range []protocol.Command{createCmd, revokeCmd, listCmd} {
		req := protocol.NewRequest(node.ID(), cmd)
		scope := protocol.DefaultPluginContext()
		req.Plugin = &scope
		if _, err := node.authorizeCommand(ctx, node.ID(), req); err == nil {
			t.Fatalf("plugin request allowed for %s", cmd.Kind)
		}
	}

	// 3. Captured dispatch callbacks (capturedDispatchKey{} in ctx) MUST be denied for create and revoke.
	var localUser protocol.User
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		localUser, err = store.LocalUser(ctx, db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	capturedCtx := store.WithUser(ctx, localUser)
	for _, cmd := range []protocol.Command{createCmd, revokeCmd} {
		req := protocol.NewRequest(node.ID(), cmd)
		if _, err := node.dispatchCaptured(capturedCtx, node.ID(), req); err == nil {
			t.Fatalf("captured dispatch allowed for %s", cmd.Kind)
		} else {
			var fault *protocol.Fault
			if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodePermissionDenied {
				t.Fatalf("captured dispatch %s error = %v, want permission_denied", cmd.Kind, err)
			}
		}
	}

	// 4. Non-local remote peer (!user.Local) MUST be denied for create, revoke, and list.
	for _, cmd := range []protocol.Command{createCmd, revokeCmd, listCmd} {
		resp := dispatchFixture(t, node, remotePeer, protocol.NewRequest(node.ID(), cmd))
		if resp.Fault == nil || resp.Fault.Code != protocol.ErrorCodePermissionDenied {
			t.Fatalf("remote peer %s response = %+v, want permission_denied", cmd.Kind, resp)
		}
	}

	// 5. nodeModuleHost.ForwardModuleCommand MUST reject list, create, and revoke.
	modHost := nodeModuleHost{node: node, moduleID: "assistant"}
	for _, cmd := range []protocol.Command{listCmd, createCmd, revokeCmd} {
		if _, err := modHost.ForwardModuleCommand(capturedCtx, node.ID(), cmd); err == nil {
			t.Fatalf("ForwardModuleCommand allowed %s", cmd.Kind)
		} else {
			var fault *protocol.Fault
			if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodePermissionDenied {
				t.Fatalf("ForwardModuleCommand %s error = %v, want permission_denied", cmd.Kind, err)
			}
		}
	}

	// 6. Host.ListStandingApprovals is strictly read-only and auto-scoped to h.moduleID.
	grantsAssistant, err := modHost.ListStandingApprovals(ctx, &proj.ID)
	if err != nil || len(grantsAssistant) != 1 || grantsAssistant[0].ID != created.ID {
		t.Fatalf("assistant Host.ListStandingApprovals = %+v, err=%v", grantsAssistant, err)
	}
	otherModHost := nodeModuleHost{node: node, moduleID: "other-module"}
	grantsOther, err := otherModHost.ListStandingApprovals(ctx, &proj.ID)
	if err != nil || len(grantsOther) != 0 {
		t.Fatalf("other-module saw assistant grants: %+v, err=%v", grantsOther, err)
	}
	if _, err := modHost.ListStandingApprovals(store.WithUser(ctx, remoteUser), &proj.ID); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-local Host.ListStandingApprovals = %v, want permission_denied", err)
	}

	// 7. Local user can revoke cleanly.
	revoked := commandFixture(t, node, revokeCmd).Data.(protocol.StandingApproval)
	if revoked.RevokedAtMs == nil || revoked.Revision != 2 {
		t.Fatalf("unexpected revoked grant: %+v", revoked)
	}
	grantsAfterRevoke, err := modHost.ListStandingApprovals(ctx, &proj.ID)
	if err != nil || len(grantsAfterRevoke) != 0 {
		t.Fatalf("revoked grant still returned by Host.ListStandingApprovals: %+v, err=%v", grantsAfterRevoke, err)
	}
}

func TestStandingApprovalProjectTaskStartEndToEndAndImmediateRevocation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	script := &harnessToolScript{}
	permissions := make(chan protocol.Permission, 4)
	const moduleID = "fixture-project-tasks"
	node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless: true,
		MCP:      fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{
			Modules: []moduleapi.Module{
				projectTaskFixtureModule{
					serviceTestModule:     serviceTestModule(moduleID),
					permissions:           permissions,
					operation:             protocol.ToolOperationStartProjectTask,
					allowStandingApproval: true,
				},
			},
		},
		Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = node.Stop(context.Background()) }()

	provider := seedFixtureModelProvider(t, node)
	project := protocol.DefaultProjectsDraft()
	project.Name, project.Path = "Autonomous Target", t.TempDir()
	project.Source = protocol.ProjectsSource{Kind: "local"}
	target := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: project}).Data.(protocol.Project)

	// Create a standing grant for (moduleID, project_tasks.start, target).
	maxUses := uint64(5)
	grant := commandFixture(t, node, protocol.Command{
		Kind: "create_standing_approval",
		Data: protocol.StandingApprovalDraft{
			Module:    moduleID,
			Operation: protocol.ToolOperationStartProjectTask,
			Scope:     protocol.StandingApprovalScope{Project: &target.ID},
			MaxUses:   &maxUses,
			Note:      "auto dispatch",
		},
	}).Data.(protocol.StandingApproval)

	input1 := protocol.StartProjectTaskInput{Project: target.ID, Message: "Run via standing grant"}
	args1, err := json.Marshal(input1)
	if err != nil {
		t.Fatal(err)
	}
	script.mu.Lock()
	script.calls = [][2]string{{fixtureProjectTaskTool, string(args1)}}
	script.mu.Unlock()

	feed, err := node.Subscribe(ctx, node.ID(), protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()

	// Start turn #1: must auto-approve via standing grant WITHOUT ever waiting for user approval!
	draft1 := protocol.DefaultConversationStart()
	draft1.Association = &protocol.ConversationAssociation{Namespace: moduleID, Kind: "bot", ID: "direct-message"}
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider, cfg.Model, cfg.Permission, cfg.Mode = provider.ID, provider.DefaultModel, protocol.PermissionAsk, protocol.WorkModeCode
	draft1.Config, draft1.Execution, draft1.Message.Text = &cfg, protocol.ConversationExecutionModel, "Dispatch task 1"
	turn1 := commandFixture(t, node, protocol.Command{Kind: "start_session", Data: draft1}).Data.(protocol.QueuedTurn)

	for {
		var history protocol.ConversationHistory
		var count int
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(ctx, db, turn1.Session, nil, 100)
			if err != nil {
				return err
			}
			return db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE project=?1", target.ID.String()).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		for _, app := range history.Page.Approvals {
			if app.State == protocol.ConversationApprovalStatePending {
				t.Fatalf("standing grant turn entered Pending state: %+v", app)
			}
		}
		done := false
		for _, run := range history.Page.Runs {
			if run.Status == protocol.ConversationStatusFailed {
				t.Fatalf("turn1 failed: %+v", run.Error)
			}
			if run.Status == protocol.ConversationStatusCompleted {
				if count != 1 {
					t.Fatalf("standing grant did not launch task session: count=%d", count)
				}
				if len(history.Page.Approvals) != 1 {
					t.Fatalf("expected 1 canonical approval record, got %d", len(history.Page.Approvals))
				}
				app := history.Page.Approvals[0]
				if app.State != protocol.ConversationApprovalStateApproved || app.Source != protocol.ConversationApprovalSourceStandingGrant || app.StandingGrant == nil || *app.StandingGrant != grant.ID || app.CanRemember {
					t.Fatalf("canonical standing approval record mismatch: %+v", app)
				}
				done = true
			}
		}
		if done {
			break
		}
		if _, err := feed.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// Verify uses counter incremented to 1 and revision advanced to 2.
	listed := commandFixture(t, node, protocol.Command{
		Kind: "list_standing_approvals",
		Data: protocol.CommandListStandingApprovalsPayload{Module: moduleID},
	}).Data.([]protocol.StandingApproval)
	if len(listed) != 1 || listed[0].Uses != 1 || listed[0].Revision != 2 {
		t.Fatalf("grant after 1 use = %+v", listed)
	}

	// Immediately revoke the standing grant!
	commandFixture(t, node, protocol.Command{
		Kind: "revoke_standing_approval",
		Data: protocol.CommandRevokeStandingApprovalPayload{ID: grant.ID, ExpectedRevision: listed[0].Revision},
	})

	// Start turn #2 calling the exact same tool/project -> must fall back to normal Pending user approval!
	input2 := protocol.StartProjectTaskInput{Project: target.ID, Message: "Must prompt after revoke"}
	args2, err := json.Marshal(input2)
	if err != nil {
		t.Fatal(err)
	}
	script.mu.Lock()
	script.calls = [][2]string{{fixtureProjectTaskTool, string(args2)}}
	script.mu.Unlock()

	draft2 := protocol.DefaultConversationStart()
	draft2.Association = &protocol.ConversationAssociation{Namespace: moduleID, Kind: "bot", ID: "direct-message-2"}
	draft2.Config, draft2.Execution, draft2.Message.Text = &cfg, protocol.ConversationExecutionModel, "Dispatch task 2"
	turn2 := commandFixture(t, node, protocol.Command{Kind: "start_session", Data: draft2}).Data.(protocol.QueuedTurn)

	var prompted bool
	for {
		var history protocol.ConversationHistory
		var count int
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(ctx, db, turn2.Session, nil, 100)
			if err != nil {
				return err
			}
			return db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE project=?1", target.ID.String()).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		if !prompted && count != 1 {
			t.Fatalf("revoked grant still auto-started a 2nd session: count=%d", count)
		}
		for _, app := range history.Page.Approvals {
			if app.State == protocol.ConversationApprovalStatePending {
				if app.Source != protocol.ConversationApprovalSourceUser || app.StandingGrant != nil || app.CanRemember {
					t.Fatalf("fallback approval was not a normal one-time user prompt: %+v", app)
				}
				prompted = true
				commandFixture(t, node, protocol.Command{
					Kind: "resolve_approval",
					Data: protocol.CommandResolveApprovalPayload{
						Session:  turn2.Session,
						Approval: app.ID,
						Decision: protocol.ConversationDecision{Kind: "deny"},
					},
				})
			}
		}
		done := false
		for _, run := range history.Page.Runs {
			if run.Status == protocol.ConversationStatusFailed {
				t.Fatalf("turn2 failed: %+v", run.Error)
			}
			if run.Status == protocol.ConversationStatusCompleted {
				if !prompted || count != 1 {
					t.Fatalf("turn2 did not fall back to user prompt: prompted=%v count=%d", prompted, count)
				}
				done = true
			}
		}
		if done {
			break
		}
		if _, err := feed.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStandingApprovalRequiresToolOptIn(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	script := &harnessToolScript{}
	permissions := make(chan protocol.Permission, 4)
	const moduleID = "fixture-project-tasks"
	// allowStandingApproval is intentionally left false (default).
	node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless: true,
		MCP:      fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{
			Modules: []moduleapi.Module{
				projectTaskFixtureModule{
					serviceTestModule: serviceTestModule(moduleID),
					permissions:       permissions,
					operation:         protocol.ToolOperationStartProjectTask,
				},
			},
		},
		Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = node.Stop(context.Background()) }()

	provider := seedFixtureModelProvider(t, node)
	project := protocol.DefaultProjectsDraft()
	project.Name, project.Path = "Opt-In Guarded Project", t.TempDir()
	project.Source = protocol.ProjectsSource{Kind: "local"}
	target := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: project}).Data.(protocol.Project)

	// Create an active matching all-project grant for (moduleID, project_tasks.start).
	maxUses := uint64(5)
	commandFixture(t, node, protocol.Command{
		Kind: "create_standing_approval",
		Data: protocol.StandingApprovalDraft{
			Module:    moduleID,
			Operation: protocol.ToolOperationStartProjectTask,
			MaxUses:   &maxUses,
			Note:      "active grant must not skip opt-out tool",
		},
	})

	input := protocol.StartProjectTaskInput{Project: target.ID, Message: "Must still prompt"}
	args, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	script.mu.Lock()
	script.calls = [][2]string{{fixtureProjectTaskTool, string(args)}}
	script.mu.Unlock()

	feed, err := node.Subscribe(ctx, node.ID(), protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()

	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: moduleID, Kind: "bot", ID: "direct-message-opt-out"}
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider, cfg.Model, cfg.Permission, cfg.Mode = provider.ID, provider.DefaultModel, protocol.PermissionAsk, protocol.WorkModeCode
	draft.Config, draft.Execution, draft.Message.Text = &cfg, protocol.ConversationExecutionModel, "Dispatch without opt-in"
	turn := commandFixture(t, node, protocol.Command{Kind: "start_session", Data: draft}).Data.(protocol.QueuedTurn)

	var prompted bool
	for {
		var history protocol.ConversationHistory
		var count int
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(ctx, db, turn.Session, nil, 100)
			if err != nil {
				return err
			}
			return db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE project=?1", target.ID.String()).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("tool without AllowStandingApproval bypassed approval and started %d task session(s)", count)
		}
		for _, app := range history.Page.Approvals {
			if app.State == protocol.ConversationApprovalStatePending {
				if app.Source != protocol.ConversationApprovalSourceUser || app.StandingGrant != nil || app.CanRemember {
					t.Fatalf("expected normal one-time user prompt, got: %+v", app)
				}
				prompted = true
				commandFixture(t, node, protocol.Command{
					Kind: "resolve_approval",
					Data: protocol.CommandResolveApprovalPayload{
						Session:  turn.Session,
						Approval: app.ID,
						Decision: protocol.ConversationDecision{Kind: "deny"},
					},
				})
			}
		}
		done := false
		for _, run := range history.Page.Runs {
			if run.Status == protocol.ConversationStatusFailed {
				t.Fatalf("turn failed: %+v", run.Error)
			}
			if run.Status == protocol.ConversationStatusCompleted {
				if !prompted || count != 0 {
					t.Fatalf("turn did not wait for user approval: prompted=%v count=%d", prompted, count)
				}
				done = true
			}
		}
		if done {
			break
		}
		if _, err := feed.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}

	listed := commandFixture(t, node, protocol.Command{
		Kind: "list_standing_approvals",
		Data: protocol.CommandListStandingApprovalsPayload{Module: moduleID},
	}).Data.([]protocol.StandingApproval)
	if len(listed) != 1 || listed[0].Uses != 0 || listed[0].Revision != 1 {
		t.Fatalf("standing grant was unexpectedly consumed: %+v", listed)
	}
}
