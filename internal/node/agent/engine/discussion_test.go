package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLegacyBotPlanAndFullDoNotControlTools(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(call("shell", "run_command", `{}`), call("file", "read_file", `{}`),
			call("spawn", "spawn_agent", `{}`), call("load", "load_skill", `{}`),
			call("discover", "tool_search", `{}`), call("by_name", "call_tool", `{}`),
			call("spoof", "counterfeit", `{}`), call("read", "list_project_tasks", `{}`),
			call("create", "create_project_todo", `{}`), call("assign", "assign_project_task_owner", `{}`),
			call("dispatch", "dispatch_project_task", `{}`), finish()),
		response(text("Discussion is complete."), finish()),
	}}
	var forbidden, admitted, boundHooks atomic.Int32
	readOp := protocol.ToolOperationReadProjectTask
	blocked := func(context.Context, canonical.ToolRequest) ToolResult {
		forbidden.Add(1)
		return ToolResult{Value: "not permitted"}
	}
	allowed := func(context.Context, canonical.ToolRequest) ToolResult {
		admitted.Add(1)
		return ToolResult{Value: "ok"}
	}
	f := newFixture(t, m, objectTool("run_command", false, false, blocked))
	var actor protocol.User
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		actor, err = store.LocalUser(f.ctx, db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Project dispatch approval is resolved by the authenticated source actor.
	f.ctx = store.WithUser(f.ctx, actor)
	f.r.hooksForTurn = func(context.Context, *store.AgentInvocation) *hooks.Binding {
		boundHooks.Add(1)
		return nil
	}
	f.r.toolsForTurn = func(_ context.Context, inv *store.AgentInvocation) ([]Tool, error) {
		if !inv.Session.IsSailryBotDiscussion() || inv.Turn.Config.Mode != protocol.WorkModeCode || inv.Turn.Config.Permission != protocol.PermissionAsk {
			t.Errorf("legacy capture was not normalized: %+v", inv.Turn.Config)
		}
		return []Tool{
			discussionProjectFixture("list_project_tasks", protocol.ToolOperationReadProjectTask, true, false, allowed),
			discussionProjectFixture("create_project_todo", protocol.ToolOperationCreateProjectTodo, false, false, allowed),
			discussionProjectFixture("assign_project_task_owner", protocol.ToolOperationAssignProjectTaskOwner, false, false, allowed),
			discussionProjectFixture("dispatch_project_task", protocol.ToolOperationStartProjectTask, false, true, blocked),
			discussionProjectFixture("read_file", protocol.ToolOperationReadFile, true, false, blocked),
			{Definition: FunctionTool("counterfeit", "Wrong binding", nil), ReadOnly: true, Execute: blocked,
				Binding: &store.ApprovalBinding{Tool: "counterfeit", Operation: &readOp}},
		}, nil
	}
	config := f.session.Config
	config.Mode, config.Permission = protocol.WorkModePlan, protocol.PermissionFull
	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "sailry-code", Kind: "assistant", ID: "sailry"}
	draft.Config, draft.Execution, draft.Message.Text = &config, protocol.ConversationExecutionModel, "Discuss project work."
	turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	// Simulate a queue created before the discussion policy. The revised capture
	// must not depend on the sender normalizing the stored settings.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		body, err := json.Marshal(config)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(f.ctx, `UPDATE session_revisions SET config=?1 WHERE session=?2 AND revision=?3`, body, turn.Session.String(), turn.Revision); err != nil {
			return err
		}
		_, err = db.ExecContext(f.ctx, `UPDATE turns SET config_override=NULL WHERE id=?1`, turn.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	approval := f.waitingApproval()
	if approval.Turn != turn.ID || approval.Source != protocol.ConversationApprovalSourceUser || approval.CanRemember ||
		approval.State != protocol.ConversationApprovalStatePending || admitted.Load() != 3 {
		t.Fatalf("expected three direct operations and one explicit dispatch approval, got %+v and %d direct operations", approval, admitted.Load())
	}
	f.command("resolve_approval", &protocol.CommandResolveApprovalPayload{Session: turn.Session, Approval: approval.ID, Decision: protocol.ConversationDecision{Kind: "deny"}})
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	if forbidden.Load() != 0 || boundHooks.Load() != 0 || m.count() != 2 {
		t.Fatalf("forbidden effects=%d hooks=%d model calls=%d", forbidden.Load(), boundHooks.Load(), m.count())
	}
	for _, request := range m.calls {
		names := offeredNames(request)
		slices.Sort(names)
		if !slices.Equal(names, []string{"assign_project_task_owner", "create_project_todo", "dispatch_project_task", "list_project_tasks"}) {
			t.Fatalf("wrong discussion catalog: %v", names)
		}
	}
}

func TestBotRoleToolsRemainAnUpperBound(t *testing.T) {
	t.Parallel()
	for _, readOnly := range []bool{true, false} {
		name := "read-write role with an allowlist"
		if readOnly {
			name = "read-only role with a write on its allowlist"
		}
		t.Run(name, func(t *testing.T) {
			m := &scriptedModel{scripts: []script{response(text("Done."), finish())}}
			f := newFixture(t, m)
			callbacks := func(context.Context, canonical.ToolRequest) ToolResult { return ToolResult{} }
			f.r.toolsForTurn = func(context.Context, *store.AgentInvocation) ([]Tool, error) {
				return []Tool{
					discussionProjectFixture("list_project_tasks", protocol.ToolOperationReadProjectTask, true, false, callbacks),
					discussionProjectFixture("assign_project_task_owner", protocol.ToolOperationAssignProjectTaskOwner, false, false, callbacks),
					discussionProjectFixture("create_project_todo", protocol.ToolOperationCreateProjectTodo, false, false, callbacks),
				}, nil
			}
			role := protocol.DefaultRoleProfile()
			role.ID, role.Key, role.Name, role.ReadOnly = protocol.NewRoleID(), "reviewer", "Reviewer", readOnly
			role.Tools = &[]protocol.PluginConversationTool{
				{Kind: "builtin", Data: &protocol.PluginConversationToolBuiltinPayload{Name: "list_project_tasks"}},
				{Kind: "builtin", Data: &protocol.PluginConversationToolBuiltinPayload{Name: "assign_project_task_owner"}},
			}
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}})
				if err == nil {
					role = out.Data.(protocol.RoleProfile)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			draft := protocol.DefaultConversationStart()
			draft.Association = &protocol.ConversationAssociation{Namespace: "sailry-code", Kind: "assistant", ID: "role:" + role.ID.String()}
			draft.Config, draft.Message.Text, draft.Execution = &f.session.Config, "Review project work.", protocol.ConversationExecutionTeam
			draft.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
			turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
			f.start()
			f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
			if m.count() != 1 {
				t.Fatalf("role Bot should reply directly, got %d calls", m.count())
			}
			want := []string{"list_project_tasks"}
			if !readOnly {
				want = append(want, "assign_project_task_owner")
			}
			got := offeredNames(m.calls[0])
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("role tools = %v, want %v", got, want)
			}
		})
	}
}

func discussionProjectFixture(name string, op protocol.ToolOperation, readonly, approval bool, execute func(context.Context, canonical.ToolRequest) ToolResult) Tool {
	tool := objectTool(name, readonly, readonly, execute)
	tool.Binding = &store.ApprovalBinding{Tool: name, Operation: &op, DiscussionProject: true}
	tool.Approval, tool.Deferred = approval, true
	return tool
}
