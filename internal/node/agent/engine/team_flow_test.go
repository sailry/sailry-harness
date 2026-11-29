package engine

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSquadFlowExecutesMembersAndHandsReviewBack(t *testing.T) {
	t.Parallel()
	model := &scriptedModel{}
	for i, verdict := range []struct {
		passed bool
		result string
	}{
		{true, "Implement the selected policy, then inspect the change."},
		{true, "Implementation v1."}, {false, "Tighten the boundary condition."},
		{true, "Implementation v2 fixes the boundary."}, {true, "Reviewed the corrected boundary."}, {true, "Regression test passed."},
	} {
		body, _ := json.Marshal(map[string]any{"passed": verdict.passed, "result": verdict.result})
		model.scripts = append(model.scripts, response(call(fmt.Sprintf("report%d", i), "report_team_step", string(body)), finish()), response(text("Handoff recorded."), finish()))
	}
	f := newFixture(t, model)
	if err := os.Chmod(f.r.profile, 0700); err != nil {
		t.Fatal(err)
	}
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "release", "Release"
	notes := make(map[protocol.RoleID]string)
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		for _, key := range []string{"reviewer", "builder"} {
			r := protocol.DefaultRoleProfile()
			r.ID, r.Key, r.Name, r.Instructions = protocol.NewRoleID(), key, key, "Act as "+key+"."
			_, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: r}})
			if err != nil {
				return err
			}
			notes[r.ID] = "private-notebook-fixture/" + key
			_, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "save_bot_memory", Data: &protocol.SaveBotMemory{Role: r.ID, Text: notes[r.ID]}})
			if err != nil {
				return err
			}
			team.Members = append(team.Members, r.ID)
		}
		team.Flow = &protocol.TeamFlow{Steps: []protocol.TeamFlowStep{
			{Kind: protocol.TeamFlowImplement, Role: team.Members[1]},
			{Kind: protocol.TeamFlowReview, Role: team.Members[0]},
			{Kind: protocol.TeamFlowTest, Role: team.Members[1]},
		}}
		_, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	draft := protocol.DefaultConversationStart()
	draft.Config, draft.Execution, draft.Team = &f.session.Config, protocol.ConversationExecutionTeam, &protocol.TeamSelection{ID: team.ID}
	draft.Message.Text = "Verify the policy change."
	root := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	var flow *protocol.TeamFlowRun
	for {
		err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			var err error
			flow, err = store.ReadTeamFlow(f.ctx, db, root.Session, &root.ID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if flow.Status != protocol.TeamFlowRunning {
			break
		}
		select {
		case <-f.changed:
		case <-f.ctx.Done():
			t.Fatalf("flow did not finish: %+v", flow)
		}
	}
	if flow.Status != protocol.TeamFlowCompleted || flow.Lead != team.Members[0] || flow.MaxRounds != 3 || flow.Round != 2 || len(flow.Attempts) != 6 {
		t.Fatalf("finished flow: %+v", flow)
	}
	steps := []int{}
	for _, a := range flow.Attempts {
		steps = append(steps, a.Step)
		if a.Result == "" || a.Turn == (protocol.TurnID{}) {
			t.Fatalf("missing turn outcome: %+v", a)
		}
		if a.Step >= 0 && a.Role != team.Flow.Steps[a.Step].Role {
			t.Fatalf("wrong actor: %+v", a)
		}
	}
	if !slices.Equal(steps, []int{-1, 0, 1, 0, 1, 2}) || flow.Attempts[2].Status != "rejected" || model.count() != 12 {
		t.Fatalf("unexpected relay: %+v, %d requests", flow.Attempts, model.count())
	}
	if flow.Attempts[0].Role != flow.Lead {
		t.Fatalf("planning actor = %v, want lead %v", flow.Attempts[0].Role, flow.Lead)
	}
	model.mu.Lock()
	calls := slices.Clone(model.calls)
	model.mu.Unlock()
	for i, call := range calls {
		actor := flow.Attempts[i/2].Role
		prompt, err := json.Marshal(call.Prompt)
		if err != nil {
			t.Fatal(err)
		}
		for role, note := range notes {
			want := 0
			if role == actor {
				want = 1
			}
			if got := bytes.Count(prompt, []byte(note)); got != want {
				t.Errorf("model call %d for %v contains %q %d times, want %d", i, actor, note, got, want)
			}
		}
	}
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		history, err := store.ReadConversation(f.ctx, db, root.Session, nil, 100)
		if err != nil {
			return err
		}
		if len(history.Page.Runs) != len(flow.Attempts) || history.Page.NextBefore != nil {
			return fmt.Errorf("incomplete shared history: %d runs, cursor %v", len(history.Page.Runs), history.Page.NextBefore)
		}
		data, err := json.Marshal(history)
		if err != nil {
			return err
		}
		for _, note := range notes {
			if bytes.Contains(data, []byte(note)) {
				t.Errorf("shared conversation history includes %q", note)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
