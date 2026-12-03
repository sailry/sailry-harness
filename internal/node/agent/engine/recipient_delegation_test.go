package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func addAddressedFixtureModel(f *engineFixture, db *sql.Conn, name string) error {
	provider := f.session.Config.Provider.String()
	var raw []byte
	if err := db.QueryRowContext(f.ctx, `SELECT json_extract(body,'$.provider.models[0]') FROM providers WHERE id=?1`, provider).Scan(&raw); err != nil {
		return err
	}
	var selected protocol.ConversationModel
	if err := json.Unmarshal(raw, &selected); err != nil {
		return err
	}
	selected.ID = name
	raw, err := json.Marshal(selected)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(f.ctx, `UPDATE providers SET body=json_insert(body,'$.provider.models[#]',json(?2)) WHERE id=?1`, provider, string(raw))
	return err
}

func TestAddressedTeamUsesLeadModelAndInstructions(t *testing.T) {
	t.Parallel()
	lead := &scriptedModel{scripts: []script{response(text("Team lead reply"), finish())}}
	f := newFixture(t, lead)
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "review", "Review"
	team.Model = &protocol.RoleModel{Provider: f.session.Config.Provider, Model: "team-model"}
	team.Instructions = "Lead the review with the selected team instructions."
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if err := addAddressedFixtureModel(f, db, team.Model.Model); err != nil {
			return err
		}
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err == nil {
			team = out.Data.(protocol.TeamProfile)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft := protocol.DefaultConversationStart()
	draft.Config, draft.Execution = &f.session.Config, protocol.ConversationExecutionModel
	draft.Association = &protocol.ConversationAssociation{
		Namespace: "example-product", Kind: protocol.NamedGroupChatAssociationKind, ID: "review-room",
		Members: &protocol.GroupChatMembers{Teams: []protocol.TeamID{team.ID}},
	}
	draft.Message = protocol.ConversationInput{Text: "Review the plan", References: []protocol.ConversationReference{{
		Label: "@Not the team name", Target: protocol.ConversationReferenceTarget{Kind: "team", Data: protocol.TeamReference{ID: team.ID, Revision: team.Revision}},
	}}}
	turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	capturedName := team.Name
	team.Name = "Renamed after admission"
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team, ExpectedRevision: team.Revision}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stream := observeAddressedReply(f, turn.Session)
	bound := make(chan model.Binding, 1)
	f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
		bound <- binding
		return lead, nil
	}
	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	if binding := <-bound; binding.Config.Model != team.Model.Model || binding.Session != turn.Session || lead.count() != 1 {
		t.Fatalf("team recipient did not invoke its lead model: %+v", binding)
	}
	if got := promptText(lead.calls[0]); !strings.Contains(got, team.Instructions) || !strings.Contains(got, draft.Message.Text) {
		t.Fatalf("lead model request lost its capture: %s", got)
	}
	if len(lead.calls[0].Tools) != 0 {
		t.Fatalf("group lead acquired tools without a scoped module: %+v", lead.calls[0].Tools)
	}
	checkAddressedReply(f, turn, stream, map[string]replySignature{
		"Team lead reply": {"assistant", capturedName},
	}, true)
}

func TestGroupChatToolPolicyRejectsDirectCallsAndDiscovery(t *testing.T) {
	t.Parallel()
	model := &scriptedModel{scripts: []script{
		response(
			call("spawn", "spawn_agent", `{"task":"Run work"}`),
			call("guess", "run_command", `{"command":"echo not allowed"}`),
			call("file", "plugin_file", `{}`),
			call("discover", "tool_search", `{"query":"select:run_command,plugin_file"}`),
			call("load", "call_tool", `{"name":"run_command","arguments":{"command":"echo not allowed"}}`),
			call("read", "read_project_task", `{}`), finish()),
		response(text("Only project progress was available."), finish()),
	}}
	var forbidden, reads atomic.Int32
	blocked := func(context.Context, canonical.ToolRequest) ToolResult {
		forbidden.Add(1)
		return ToolResult{Value: "unexpected effect"}
	}
	f := newFixture(t, model, objectTool("run_command", true, true, blocked))
	f.r.toolsForTurn = func(context.Context, *store.AgentInvocation) ([]Tool, error) {
		read := objectTool("read_project_task", true, true, func(context.Context, canonical.ToolRequest) ToolResult {
			reads.Add(1)
			return ToolResult{Value: "project progress result"}
		})
		run := objectTool("run_command", true, true, blocked)
		plugin := objectTool("plugin_file", true, true, blocked)
		start := objectTool("start_project_task", false, false, blocked)
		readOp, runOp, startOp := protocol.ToolOperationReadProjectTask, protocol.ToolOperationRunCommand, protocol.ToolOperationStartProjectTask
		read.Binding = &store.ApprovalBinding{Tool: read.Definition.Name, Operation: &readOp}
		run.Binding = &store.ApprovalBinding{Tool: run.Definition.Name, Operation: &runOp}
		plugin.Binding = &store.ApprovalBinding{Owner: protocol.PluginReference{Name: "fixture"}, Tool: plugin.Definition.Name, Operation: &readOp}
		start.Binding = &store.ApprovalBinding{Tool: start.Definition.Name, Operation: &startOp}
		start.Approval = true
		read.Deferred, run.Deferred, plugin.Deferred, start.Deferred = true, true, true, true
		return []Tool{read, start, run, plugin}, nil
	}
	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "fixture", Kind: protocol.GroupChatAssociationKind, ID: "discussion"}
	draft.Config, draft.Execution, draft.Message.Text = &f.session.Config, protocol.ConversationExecutionModel, "Check project progress"
	turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	if model.count() != 2 || reads.Load() != 1 || forbidden.Load() != 0 {
		t.Fatalf("requests=%d project reads=%d forbidden effects=%d", model.count(), reads.Load(), forbidden.Load())
	}
	for _, request := range model.calls {
		names := offeredNames(request)
		slices.Sort(names)
		if !slices.Equal(names, []string{"read_project_task", "start_project_task"}) {
			t.Fatalf("discussion exposed the wrong catalog: %v", names)
		}
	}
}

func TestAddressedRoleExecutesUnderCapturedPermissions(t *testing.T) {
	t.Parallel()
	for _, scope := range []string{"ordinary", "legacy group", "named group"} {
		t.Run(scope, func(t *testing.T) {
			group := scope != "ordinary"
			t.Parallel()
			main := &scriptedModel{scripts: []script{response(text("Parent reply"), finish())}}
			child := &scriptedModel{scripts: []script{response(text("Role result"), finish())}}
			f := newFixture(t, main)
			initial := f.session
			var role protocol.RoleProfile
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				if err := addAddressedFixtureModel(f, db, "role-model"); err != nil {
					return err
				}
				role = protocol.DefaultRoleProfile()
				role.ID, role.Key, role.Name, role.ReadOnly = protocol.NewRoleID(), "reviewer", "Reviewer", true
				role.Model = &protocol.RoleModel{Provider: initial.Config.Provider, Model: "role-model"}
				role.Instructions = "Use the captured reviewer instructions."
				out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}})
				if err == nil {
					role = out.Data.(protocol.RoleProfile)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			selected := protocol.RoleReference{ID: role.ID, Revision: role.Revision}
			if !group {
				f.session = f.command("set_session_roles", &protocol.CommandSetSessionRolesPayload{Session: initial.ID, ExpectedRevision: initial.Revision, Roles: []protocol.RoleReference{selected}}).Data.(protocol.Session)
				// The ordinary conversation must use its existing roster even when
				// the current role no longer has the same model or permissions.
				role.ReadOnly, role.Model, role.Instructions, role.Name = false, nil, "Do not use current catalogue instructions.", "Renamed reviewer"
				if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
					_, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role, ExpectedRevision: role.Revision}})
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			message := protocol.ConversationInput{Text: "Review the bounded task", References: []protocol.ConversationReference{{
				Label: "@Not the role name", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: selected},
			}}}
			var turn protocol.QueuedTurn
			if group {
				draft := protocol.DefaultConversationStart()
				draft.Config, draft.Execution, draft.Message = &initial.Config, protocol.ConversationExecutionModel, message
				draft.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.GroupChatAssociationKind, ID: "sailry"}
				if scope == "named group" {
					draft.Association.Kind = protocol.NamedGroupChatAssociationKind
					draft.Association.Members = &protocol.GroupChatMembers{Roles: []protocol.RoleID{role.ID}}
				}
				turn = f.command("start_session", &draft).Data.(protocol.QueuedTurn)
				if scope == "legacy group" {
					// Exercise a pending turn stored before direct group replies.
					if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
						_, err := db.ExecContext(f.ctx, `UPDATE turns SET config_override=NULL, roles=json_remove(roles,'$.reply_speaker') WHERE id=?1`, turn.ID.String())
						return err
					}); err != nil {
						t.Fatal(err)
					}
				}
				// A queued discussion must not switch to the latest role or label
				// another model's reply with the name from its captured role.
				role.ReadOnly, role.Model, role.Instructions, role.Name = false, nil, "Do not use current catalogue instructions.", "Renamed reviewer"
				if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
					_, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role, ExpectedRevision: role.Revision}})
					return err
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				turn = f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: message}).Data.(protocol.QueuedTurn)
			}
			var gotRole model.Binding
			roleBinding := make(chan model.Binding, 1)
			f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
				if binding.Config.Model != "role-model" {
					return main, nil
				}
				select {
				case roleBinding <- binding:
				default:
				}
				return child, nil
			}
			const workerContext = "private reviewer memory fixture"
			const parentContext = "private parent memory fixture"
			f.r.modelContextForTurn = func(_ context.Context, inv *store.AgentInvocation) ([]string, error) {
				if inv.ExecutingBot() == role.ID {
					return []string{workerContext}, nil
				}
				if inv.Session.Delegation == nil && !group {
					return []string{parentContext}, nil
				}
				return nil, nil
			}
			stream := observeAddressedReply(f, turn.Session)
			f.start()
			f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
			want := map[string]replySignature{
				"Role result":  {"system", "Reviewer"},
				"Parent reply": {"assistant", ""},
			}
			wantMainCount := 1
			if group {
				want = map[string]replySignature{"Role result": {"assistant", "Reviewer"}}
				wantMainCount = 0
			}
			for _, requests := range []struct {
				model       *scriptedModel
				want, other string
			}{
				{child, workerContext, parentContext}, {main, parentContext, workerContext},
			} {
				requests.model.mu.Lock()
				for _, request := range requests.model.calls {
					raw, err := json.Marshal(request.Prompt)
					if err != nil || !strings.Contains(string(raw), requests.want) || strings.Contains(string(raw), requests.other) {
						t.Errorf("wrong private context for %s in %s: %s, %v", requests.want, scope, raw, err)
					}
				}
				requests.model.mu.Unlock()
			}
			checkAddressedReply(f, turn, stream, want, group)
			select {
			case gotRole = <-roleBinding:
			default:
				t.Fatal("addressed input never executed a role model")
			}
			if gotRole.Config.Mode != protocol.WorkModePlan || gotRole.Config.Model != "role-model" || child.count() != 1 || main.count() != wantMainCount || (gotRole.Session == turn.Session) != group {
				t.Fatalf("addressed role did not use the captured model/mode in the expected session: %+v", gotRole)
			}
			if got := promptText(child.calls[0]); !strings.Contains(got, "Use the captured reviewer instructions.") || !strings.Contains(got, message.Text) {
				t.Fatalf("role request lost its own instructions or original input: %s", got)
			}
			if !group {
				if got := promptText(main.calls[0]); !strings.Contains(got, "Role result") {
					t.Fatalf("lead replied without the real foreground result: %s", got)
				}
			}
			if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
				current, err := store.ReadSession(f.ctx, db, turn.Session)
				if err != nil {
					return err
				}
				if group && (current.Roles.Execution != protocol.ConversationExecutionModel || len(current.Roles.Profiles) != 0 || current.Config.Model != initial.Config.Model) {
					t.Errorf("scoped role changed the persistent group defaults: %+v", current)
				}
				state, err := store.LoadAgentState(f.ctx, db, turn.Session)
				if err != nil {
					return err
				}
				var delegated, wrapped bool
				for _, record := range state.Records {
					if record.Turn != turn.ID {
						continue
					}
					if message := record.Message(); message != nil {
						for _, block := range message.Content {
							if call, ok := block.Data.(*canonical.ToolRequest); ok && call.Name == "spawn_agent" && record.Provenance.Author == "assistant" {
								delegated = true
							}
							if text, ok := block.Data.(*canonical.TextContent); ok && text.Text == "Parent reply" && record.Provenance.Author == "assistant" {
								wrapped = true
							}
						}
					}
				}
				var children int
				if err := db.QueryRowContext(f.ctx, "SELECT count(*) FROM agent_delegations WHERE parent_turn=?1", turn.ID.String()).Scan(&children); err != nil {
					return err
				}
				if group && (delegated || wrapped || children != 0) || !group && (!delegated || !wrapped || children != 1) {
					t.Errorf("unexpected delegation or parent reply: delegated=%v wrapped=%v children=%d", delegated, wrapped, children)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
