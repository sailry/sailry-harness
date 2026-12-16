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
	if strings.Contains(promptText(lead.calls[0]), squadCoordinatorPolicy) {
		t.Fatal("a discussion recipient inherited the project squad workflow")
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

func TestProjectSessionMultiAddressedRolesSpawnParallelChildren(t *testing.T) {
	t.Parallel()
	main := &scriptedModel{scripts: []script{response(text("Parent summary"), finish())}}
	reviewerModel := &scriptedModel{scripts: []script{response(text("Reviewer result"), finish())}}
	testerModel := &scriptedModel{scripts: []script{response(text("Tester result"), finish())}}
	f := newFixture(t, main)
	initial := f.session

	var reviewer, tester protocol.RoleProfile
	var team protocol.TeamProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		for _, name := range []string{"reviewer-model", "tester-model"} {
			if err := addAddressedFixtureModel(f, db, name); err != nil {
				return err
			}
		}
		reviewer = protocol.DefaultRoleProfile()
		reviewer.ID, reviewer.Key, reviewer.Name, reviewer.ReadOnly = protocol.NewRoleID(), "reviewer", "Reviewer", true
		reviewer.Model = &protocol.RoleModel{Provider: initial.Config.Provider, Model: "reviewer-model"}
		reviewer.Instructions = "Review code carefully."
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: reviewer}})
		if err != nil {
			return err
		}
		reviewer = out.Data.(protocol.RoleProfile)

		tester = protocol.DefaultRoleProfile()
		tester.ID, tester.Key, tester.Name, tester.ReadOnly = protocol.NewRoleID(), "tester", "Tester", true
		tester.Model = &protocol.RoleModel{Provider: initial.Config.Provider, Model: "tester-model"}
		tester.Instructions = "Verify edge cases."
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: tester}})
		if err != nil {
			return err
		}
		tester = out.Data.(protocol.RoleProfile)

		team = protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "dev-team", "Dev Team"
		team.Members = []protocol.RoleID{reviewer.ID, tester.ID}
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	f.session = f.command("set_session_team", &protocol.CommandSetSessionExecutionPayload{
		Session:          initial.ID,
		ExpectedRevision: initial.Revision,
		Execution:        protocol.ConversationExecutionTeam,
		Team:             &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision},
	}).Data.(protocol.Session)

	message := protocol.ConversationInput{
		Text: "@Reviewer @Tester inspect the PR",
		References: []protocol.ConversationReference{
			{Label: "@Reviewer", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: reviewer.ID, Revision: reviewer.Revision}}},
			{Label: "@Tester", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: tester.ID, Revision: tester.Revision}}},
		},
	}
	turn := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          f.session.ID,
		ExpectedRevision: f.session.Revision,
		Message:          message,
	}).Data.(protocol.QueuedTurn)

	f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
		switch binding.Config.Model {
		case "reviewer-model":
			return reviewerModel, nil
		case "tester-model":
			return testerModel, nil
		default:
			return main, nil
		}
	}
	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)

	if reviewerModel.count() != 1 || testerModel.count() != 1 || main.count() != 1 {
		t.Fatalf("unexpected call counts: reviewer=%d tester=%d main=%d", reviewerModel.count(), testerModel.count(), main.count())
	}
	if got := promptText(reviewerModel.calls[0]); !strings.Contains(got, "Review code carefully.") || !strings.Contains(got, message.Text) {
		t.Fatalf("reviewer lost instructions or input: %s", got)
	}
	if got := promptText(testerModel.calls[0]); !strings.Contains(got, "Verify edge cases.") || !strings.Contains(got, message.Text) {
		t.Fatalf("tester lost instructions or input: %s", got)
	}
	if got := promptText(main.calls[0]); !strings.Contains(got, "Reviewer result") || !strings.Contains(got, "Tester result") {
		t.Fatalf("parent model did not receive both child results: %s", got)
	}
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var children int
		if err := db.QueryRowContext(f.ctx, "SELECT count(*) FROM agent_delegations WHERE parent_turn=?1", turn.ID.String()).Scan(&children); err != nil {
			return err
		}
		if children != 2 {
			t.Errorf("expected 2 delegated children, got %d", children)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectSessionTeamRosterRefreshesForNewlyAddedBot(t *testing.T) {
	t.Parallel()
	main := &scriptedModel{scripts: []script{response(text("Parent reply"), finish())}}
	newBotModel := &scriptedModel{scripts: []script{response(text("NewBot result"), finish())}}
	f := newFixture(t, main)
	initial := f.session

	var reviewer, newBot protocol.RoleProfile
	var team protocol.TeamProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if err := addAddressedFixtureModel(f, db, "newbot-model"); err != nil {
			return err
		}
		reviewer = protocol.DefaultRoleProfile()
		reviewer.ID, reviewer.Key, reviewer.Name = protocol.NewRoleID(), "reviewer", "Reviewer"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: reviewer}})
		if err != nil {
			return err
		}
		reviewer = out.Data.(protocol.RoleProfile)

		team = protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "dev-team", "Dev Team"
		team.Members = []protocol.RoleID{reviewer.ID}
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Bind the project session when the team has only 1 member.
	f.session = f.command("set_session_team", &protocol.CommandSetSessionExecutionPayload{
		Session:          initial.ID,
		ExpectedRevision: initial.Revision,
		Execution:        protocol.ConversationExecutionTeam,
		Team:             &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision},
	}).Data.(protocol.Session)

	// Add a 2nd Bot to the team in the catalog without calling set_session_team again.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		newBot = protocol.DefaultRoleProfile()
		newBot.ID, newBot.Key, newBot.Name, newBot.ReadOnly = protocol.NewRoleID(), "newbot", "NewBot", true
		newBot.Model = &protocol.RoleModel{Provider: initial.Config.Provider, Model: "newbot-model"}
		newBot.Instructions = "Handle fresh catalog Bot work."
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: newBot}})
		if err != nil {
			return err
		}
		newBot = out.Data.(protocol.RoleProfile)

		team.Members = append(team.Members, newBot.ID)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team, ExpectedRevision: team.Revision}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	message := protocol.ConversationInput{
		Text: "@NewBot check the newly added capability",
		References: []protocol.ConversationReference{
			{Label: "@NewBot", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: newBot.ID, Revision: newBot.Revision}}},
		},
	}
	turn := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          f.session.ID,
		ExpectedRevision: f.session.Revision,
		Message:          message,
	}).Data.(protocol.QueuedTurn)

	f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
		if binding.Config.Model == "newbot-model" {
			return newBotModel, nil
		}
		return main, nil
	}
	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)

	if newBotModel.count() != 1 || main.count() != 1 {
		t.Fatalf("unexpected call counts: newBot=%d main=%d", newBotModel.count(), main.count())
	}
	if got := promptText(main.calls[0]); !strings.Contains(got, "NewBot result") {
		t.Fatalf("parent model did not receive NewBot result: %s", got)
	}
}

func TestSetSessionRolesRejectsUnlistedCatalogRole(t *testing.T) {
	t.Parallel()
	main := &scriptedModel{scripts: []script{response(text("Parent reply"), finish())}}
	f := newFixture(t, main)
	initial := f.session

	var allowed, excluded protocol.RoleProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		allowed = protocol.DefaultRoleProfile()
		allowed.ID, allowed.Key, allowed.Name = protocol.NewRoleID(), "allowed", "Allowed"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: allowed}})
		if err != nil {
			return err
		}
		allowed = out.Data.(protocol.RoleProfile)

		excluded = protocol.DefaultRoleProfile()
		excluded.ID, excluded.Key, excluded.Name = protocol.NewRoleID(), "excluded", "Excluded"
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: excluded}})
		if err != nil {
			return err
		}
		excluded = out.Data.(protocol.RoleProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	f.session = f.command("set_session_roles", &protocol.CommandSetSessionRolesPayload{
		Session:          initial.ID,
		ExpectedRevision: initial.Revision,
		Roles:            []protocol.RoleReference{{ID: allowed.ID, Revision: allowed.Revision}},
	}).Data.(protocol.Session)

	err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		req := protocol.NewRequest(f.node, protocol.Command{
			Kind: "submit_turn",
			Data: &protocol.CommandSubmitTurnPayload{
				Session:          f.session.ID,
				ExpectedRevision: f.session.Revision,
				Message: protocol.ConversationInput{
					Text: "@Excluded should be blocked",
					References: []protocol.ConversationReference{{
						Label:  "@Excluded",
						Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: excluded.ID, Revision: excluded.Revision}},
					}},
				},
			},
		})
		_, _, err := store.ExecuteAgentCommand(f.ctx, db, f.node, "", f.node, req, f.r.clock.Now())
		return err
	})
	if err == nil {
		t.Fatal("expected set_session_roles session to reject an excluded catalog role, but submit_turn succeeded")
	}
}

func TestTeamSessionUnaddressedTurnSurvivesBrokenUnusedMemberModel(t *testing.T) {
	t.Parallel()
	main := &scriptedModel{scripts: []script{response(text("Normal reply"), finish())}}
	f := newFixture(t, main)
	initial := f.session

	var reviewer, broken protocol.RoleProfile
	var team protocol.TeamProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		reviewer = protocol.DefaultRoleProfile()
		reviewer.ID, reviewer.Key, reviewer.Name = protocol.NewRoleID(), "reviewer", "Reviewer"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: reviewer}})
		if err != nil {
			return err
		}
		reviewer = out.Data.(protocol.RoleProfile)

		team = protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "dev-team", "Dev Team"
		team.Members = []protocol.RoleID{reviewer.ID}
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	f.session = f.command("set_session_team", &protocol.CommandSetSessionExecutionPayload{
		Session:          initial.ID,
		ExpectedRevision: initial.Revision,
		Execution:        protocol.ConversationExecutionTeam,
		Team:             &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision},
	}).Data.(protocol.Session)

	// Add a second member whose bound model is later removed from its provider.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if err := addAddressedFixtureModel(f, db, "ephemeral-model"); err != nil {
			return err
		}
		broken = protocol.DefaultRoleProfile()
		broken.ID, broken.Key, broken.Name = protocol.NewRoleID(), "broken", "Broken"
		broken.Model = &protocol.RoleModel{Provider: initial.Config.Provider, Model: "ephemeral-model"}
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: broken}})
		if err != nil {
			return err
		}
		broken = out.Data.(protocol.RoleProfile)

		team.Members = append(team.Members, broken.ID)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team, ExpectedRevision: team.Revision}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		// Remove the ephemeral model from the provider catalog after adding the role.
		_, err = db.ExecContext(f.ctx, `UPDATE providers SET body=json_remove(body,'$.provider.models[#-1]') WHERE id=?1`, initial.Config.Provider.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	turn := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          f.session.ID,
		ExpectedRevision: f.session.Revision,
		Message:          protocol.ConversationInput{Text: "Just a normal message without mentions"},
	}).Data.(protocol.QueuedTurn)

	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	if main.count() != 1 {
		t.Fatalf("expected normal unaddressed turn to succeed, main.count=%d", main.count())
	}
	got := promptText(main.calls[0])
	for _, rule := range []string{"each deliverable one owner", "once its inputs are ready", "against its acceptance criteria", "one consolidated verification pass"} {
		if strings.Count(got, rule) != 1 {
			t.Errorf("team request should contain %q once", rule)
		}
	}
}

func TestProjectSessionSetSessionRolesBlocksExcludedCatalogRole(t *testing.T) {
	t.Parallel()
	main := &scriptedModel{scripts: []script{response(text("Parent reply"), finish())}}
	f := newFixture(t, main)
	initial := f.session

	var allowed, excluded protocol.RoleProfile
	var project protocol.Project
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		allowed = protocol.DefaultRoleProfile()
		allowed.ID, allowed.Key, allowed.Name = protocol.NewRoleID(), "allowed", "Allowed"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: allowed}})
		if err != nil {
			return err
		}
		allowed = out.Data.(protocol.RoleProfile)

		excluded = protocol.DefaultRoleProfile()
		excluded.ID, excluded.Key, excluded.Name = protocol.NewRoleID(), "excluded", "Excluded"
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: excluded}})
		if err != nil {
			return err
		}
		excluded = out.Data.(protocol.RoleProfile)

		project = protocol.DefaultProject()
		project.ID = protocol.NewProjectID()
		project.Name = "Scoped Project"
		_, err = db.ExecContext(f.ctx, "INSERT INTO projects(id,name,path,appearance) VALUES(?1,?2,?3,'{}')", project.ID.String(), "Scoped Project", t.TempDir())
		if err != nil {
			return err
		}
		_, err = db.ExecContext(f.ctx, "UPDATE sessions SET project=?1 WHERE id=?2", project.ID.String(), initial.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	f.session = f.command("set_session_roles", &protocol.CommandSetSessionRolesPayload{
		Session:          initial.ID,
		ExpectedRevision: initial.Revision,
		Roles:            []protocol.RoleReference{{ID: allowed.ID, Revision: allowed.Revision}},
	}).Data.(protocol.Session)
	if f.session.Project == nil || *f.session.Project != project.ID {
		t.Fatalf("expected project session, got %+v", f.session.Project)
	}

	err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		req := protocol.NewRequest(f.node, protocol.Command{
			Kind: "submit_turn",
			Data: &protocol.CommandSubmitTurnPayload{
				Session:          f.session.ID,
				ExpectedRevision: f.session.Revision,
				Message: protocol.ConversationInput{
					Text: "@Excluded should stay blocked on project session",
					References: []protocol.ConversationReference{{
						Label:  "@Excluded",
						Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: excluded.ID, Revision: excluded.Revision}},
					}},
				},
			},
		})
		_, _, err := store.ExecuteAgentCommand(f.ctx, db, f.node, "", f.node, req, f.r.clock.Now())
		return err
	})
	if err == nil {
		t.Fatal("expected project session with set_session_roles to reject excluded catalog role")
	}
}

func TestProjectSessionMentionSurvivesBrokenUnrelatedBotAndDeletedOverride(t *testing.T) {
	t.Parallel()
	main := &scriptedModel{scripts: []script{response(text("Parent reply"), finish())}}
	f := newFixture(t, main)
	initial := f.session

	var good, broken, removed protocol.RoleProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		projectID := protocol.NewProjectID()
		if _, err := db.ExecContext(f.ctx, "INSERT INTO projects(id,name,path,appearance) VALUES(?1,?2,?3,'{}')", projectID.String(), "Refresh Project", t.TempDir()); err != nil {
			return err
		}
		if _, err := db.ExecContext(f.ctx, "UPDATE sessions SET project=?1 WHERE id=?2", projectID.String(), initial.ID.String()); err != nil {
			return err
		}
		removed = protocol.DefaultRoleProfile()
		removed.ID, removed.Key, removed.Name = protocol.NewRoleID(), "removed", "Removed"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: removed}})
		if err != nil {
			return err
		}
		removed = out.Data.(protocol.RoleProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Capture default team with `removed` and give it a member-model override, then delete `removed` and add `good` + `broken`.
	f.session = f.command("set_session_team", &protocol.CommandSetSessionExecutionPayload{
		Session:          initial.ID,
		ExpectedRevision: initial.Revision,
		Execution:        protocol.ConversationExecutionTeam,
		Models: map[protocol.RoleID]protocol.RoleModel{
			removed.ID: {Provider: initial.Config.Provider, Model: initial.Config.Model},
		},
	}).Data.(protocol.Session)

	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if _, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: removed.ID, ExpectedRevision: removed.Revision}}); err != nil {
			return err
		}
		if err := addAddressedFixtureModel(f, db, "ephemeral-model"); err != nil {
			return err
		}
		broken = protocol.DefaultRoleProfile()
		broken.ID, broken.Key, broken.Name = protocol.NewRoleID(), "broken", "Broken"
		broken.Model = &protocol.RoleModel{Provider: initial.Config.Provider, Model: "ephemeral-model"}
		if _, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: broken}}); err != nil {
			return err
		}
		if _, err := db.ExecContext(f.ctx, `UPDATE providers SET body=json_remove(body,'$.provider.models[#-1]') WHERE id=?1`, initial.Config.Provider.String()); err != nil {
			return err
		}
		good = protocol.DefaultRoleProfile()
		good.ID, good.Key, good.Name = protocol.NewRoleID(), "good", "Good"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: good}})
		if err != nil {
			return err
		}
		good = out.Data.(protocol.RoleProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	turn := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          f.session.ID,
		ExpectedRevision: f.session.Revision,
		Message: protocol.ConversationInput{
			Text: "@Good please check this",
			References: []protocol.ConversationReference{{
				Label:  "@Good",
				Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: good.ID, Revision: good.Revision}},
			}},
		},
	}).Data.(protocol.QueuedTurn)
	if turn.ID == (protocol.TurnID{}) {
		t.Fatal("expected submit_turn for @Good to succeed despite broken unrelated bot and deleted override")
	}
}
