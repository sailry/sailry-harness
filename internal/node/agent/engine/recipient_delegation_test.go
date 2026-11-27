package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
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
	draft.Association = &protocol.ConversationAssociation{Namespace: "native", Kind: protocol.GroupChatAssociationKind, ID: "room"}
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
	checkAddressedReply(f, turn, stream, map[string]replySignature{
		"Team lead reply": {"assistant", capturedName},
	}, true)
}

func TestAddressedRoleExecutesUnderCapturedPermissions(t *testing.T) {
	t.Parallel()
	for _, group := range []bool{false, true} {
		name := "ordinary frozen roster"
		if group {
			name = "solo group draft"
		}
		t.Run(name, func(t *testing.T) {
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
				draft.Association = &protocol.ConversationAssociation{Namespace: "native", Kind: protocol.GroupChatAssociationKind, ID: "room"}
				turn = f.command("start_session", &draft).Data.(protocol.QueuedTurn)
			} else {
				turn = f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: message}).Data.(protocol.QueuedTurn)
			}
			var gotChild model.Binding
			childBinding := make(chan model.Binding, 1)
			f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
				if binding.Session == turn.Session {
					return main, nil
				}
				select {
				case childBinding <- binding:
				default:
				}
				return child, nil
			}
			stream := observeAddressedReply(f, turn.Session)
			f.start()
			f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
			checkAddressedReply(f, turn, stream, map[string]replySignature{
				"Role result":  {"system", "Reviewer"},
				"Parent reply": {"assistant", ""},
			}, false)
			select {
			case gotChild = <-childBinding:
			default:
				t.Fatal("addressed input never executed a role model")
			}
			if gotChild.Config.Mode != protocol.WorkModePlan || gotChild.Config.Model != "role-model" || child.count() != 1 || main.count() != 1 {
				t.Fatalf("addressed role did not use the captured model/mode once: %+v", gotChild.Config)
			}
			if got := promptText(child.calls[0]); !strings.Contains(got, "Use the captured reviewer instructions.") || !strings.Contains(got, message.Text) {
				t.Fatalf("role request lost its own instructions or original input: %s", got)
			}
			if got := promptText(main.calls[0]); !strings.Contains(got, "Role result") {
				t.Fatalf("lead replied without the real foreground result: %s", got)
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
				if !delegated || !wrapped {
					t.Errorf("missing assistant delegation or distinctly authored parent reply: delegated=%v wrapped=%v", delegated, wrapped)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
