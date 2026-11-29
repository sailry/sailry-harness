package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSquadFlowExecutesMembersAndHandsReviewBack(t *testing.T) {
	t.Parallel()
	model := &scriptedModel{}
	ready, release := make(chan struct{}), make(chan struct{})
	for i, verdict := range []struct {
		passed bool
		result string
	}{
		{true, "Implement the selected policy, then inspect the change."},
		{true, "Implementation v1."}, {false, "Tighten the boundary condition."},
		{true, "Implementation v2 fixes the boundary."}, {true, "Reviewed the corrected boundary."}, {true, "Regression test passed."},
	} {
		body, _ := json.Marshal(map[string]any{"passed": verdict.passed, "result": verdict.result})
		finishStep := response(text("Handoff recorded."), finish())
		if i == 0 {
			finishStep = waitSquadReply(ready, release, finishStep)
		}
		model.scripts = append(model.scripts, response(call(fmt.Sprintf("report%d", i), "report_team_step", string(body)), finish()), finishStep)
	}
	f := newFixture(t, model)
	team, root, notes := startTestSquad(t, f)
	select {
	case <-ready:
	case <-f.ctx.Done():
		t.Fatal("the lead did not report")
	}
	// A test the owner skipped in round one must run after the rejected
	// review sends the work through a new implementation round.
	active := readTestSquad(t, f, root)
	f.command(protocol.ControlTeamFlow, &protocol.CommandControlTeamFlowPayload{
		Session: root.Session, Turn: root.ID, ExpectedRevision: active.Revision, Step: 2, Action: "skip",
	})
	close(release)
	flow := awaitTestSquad(t, f, root)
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

func startTestSquad(t *testing.T, f *engineFixture) (protocol.TeamProfile, protocol.QueuedTurn, map[protocol.RoleID]string) {
	t.Helper()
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
	return team, f.command("start_session", &draft).Data.(protocol.QueuedTurn), notes
}

func readTestSquad(t *testing.T, f *engineFixture, root protocol.QueuedTurn) *protocol.TeamFlowRun {
	t.Helper()
	var flow *protocol.TeamFlowRun
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		flow, err = store.ReadTeamFlow(f.ctx, db, root.Session, &root.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return flow
}

func awaitTestSquad(t *testing.T, f *engineFixture, root protocol.QueuedTurn) *protocol.TeamFlowRun {
	t.Helper()
	for {
		flow := readTestSquad(t, f, root)
		if flow.Status != protocol.TeamFlowRunning {
			return flow
		}
		select {
		case <-f.changed:
		case <-f.ctx.Done():
			t.Fatalf("flow did not settle: %+v", flow)
		}
	}
}

func waitSquadReply(ready chan<- struct{}, release <-chan struct{}, next script) script {
	return func(ctx context.Context, call fantasy.Call, yield func(fantasy.StreamPart) bool) {
		close(ready)
		select {
		case <-ctx.Done():
		case <-release:
			next(ctx, call, yield)
		}
	}
}

func TestSquadFlowControlsPreserveTheActiveMembersTurn(t *testing.T) {
	t.Parallel()
	model := &scriptedModel{}
	reported, release := make(chan struct{}), make(chan struct{})
	for i, result := range []string{"Implement and verify.", "Original member's result.", "Replacement member's result.", "Review passed."} {
		body, _ := json.Marshal(map[string]any{"passed": true, "result": result})
		finishStep := response(text("Handoff recorded."), finish())
		if i == 1 {
			finishStep = waitSquadReply(reported, release, finishStep)
		}
		model.scripts = append(model.scripts, response(call(fmt.Sprintf("report%d", i), "report_team_step", string(body)), finish()), finishStep)
	}
	f := newFixture(t, model)
	team, root, _ := startTestSquad(t, f)
	select {
	case <-reported:
	case <-f.ctx.Done():
		t.Fatal("the first implementation never reported its verdict")
	}
	active := readTestSquad(t, f, root)
	control := func(run *protocol.TeamFlowRun, action string, step int, role *protocol.RoleID) *protocol.TeamFlowRun {
		t.Helper()
		f.command(protocol.ControlTeamFlow, &protocol.CommandControlTeamFlowPayload{
			Session: root.Session, Turn: root.ID, ExpectedRevision: run.Revision, Step: step, Role: role, Action: action,
		})
		return readTestSquad(t, f, root)
	}
	replacement, original := team.Members[0], team.Members[1]
	pending := control(active, "reassign", 0, &replacement)
	pending = control(pending, "skip", 2, nil)
	if pending.Pending == nil || pending.Pending.Action != "reassign" || pending.Pending.Step != 0 || pending.Pending.Role != replacement ||
		pending.Current != 0 || pending.Steps[0].Role != original || len(pending.Attempts) != 2 || pending.Attempts[1].Turn != active.Attempts[1].Turn ||
		!slices.Equal(pending.SkipSteps, []int{2}) || model.count() != 4 {
		t.Fatalf("owner controls changed a turn before it settled: %+v", pending)
	}
	close(release)
	finished := awaitTestSquad(t, f, root)
	attempts := finished.Attempts
	if finished.Status != protocol.TeamFlowCompleted || finished.Pending != nil || len(finished.SkipSteps) != 0 || len(attempts) != 5 ||
		attempts[1].Status != "passed" || attempts[1].Role != original || attempts[1].Result != "Original member's result." ||
		attempts[2].Role != replacement || attempts[2].Step != 0 || attempts[2].Turn == attempts[1].Turn || attempts[2].Result != "Replacement member's result." ||
		attempts[3].Step != 1 || attempts[4].Step != 2 || attempts[4].Status != "skipped" || attempts[4].Turn != (protocol.TurnID{}) || model.count() != 8 {
		t.Fatalf("the flow did not settle the original, replacement, review and planned skip in order: %+v", finished)
	}

}
