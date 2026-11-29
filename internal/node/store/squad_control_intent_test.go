package store

import (
	"github.com/sailry/sailry-harness/internal/protocol"
	"slices"
	"testing"
)

func (f *squadWorkFixture) control(step int, action string, role *protocol.RoleID) {
	f.t.Helper()
	flow := f.flow()
	f.command(protocol.ControlTeamFlow, &protocol.CommandControlTeamFlowPayload{Session: flow.Session, Turn: flow.Turn, Action: action, Role: role, Step: step, ExpectedRevision: flow.Revision})
}

func TestSquadControlsSurviveReviewAndStoppedTurns(t *testing.T) {
	t.Run("skip survives new review round", func(t *testing.T) {
		t.Parallel()
		withSquadWork(t, nil, func(f *squadWorkFixture) {
			f.finish(f.claim(), true)
			f.control(2, "skip", nil)
			f.finish(f.claim(), true)
			f.finish(f.claim(), false)
			if flow := f.flow(); flow.Round != 2 || !slices.Contains(flow.SkipSteps, 2) {
				t.Fatalf("review discarded owner skip: %+v", flow)
			}
			f.finish(f.claim(), true)
			f.finish(f.claim(), true)
			flow := f.flow()
			last := flow.Attempts[len(flow.Attempts)-1]
			if flow.Status != protocol.TeamFlowCompleted || last.Step != 2 || last.Status != "skipped" || last.Turn != (protocol.TurnID{}) {
				t.Fatalf("marked step ran: %+v", flow)
			}
		})
	})
	t.Run("stopped member keeps reassignment for confirmation", func(t *testing.T) {
		t.Parallel()
		withSquadWork(t, nil, func(f *squadWorkFixture) {
			f.finish(f.claim(), true)
			current := f.claim()
			role := f.team.Members[1]
			f.control(0, "reassign", &role)
			f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: current.Turn.ID})
			if _, _, err := FinishTurn(f.ctx, f.db, current.Turn.ID, protocol.ConversationStatusCancelled, nil, f.now); err != nil {
				t.Fatal(err)
			}
			held := f.flow()
			if held.Status != protocol.TeamFlowAwaitingDecision || held.Pending == nil || held.Pending.Role != role ||
				held.Pending.Step != 0 || held.Pending.Action != "reassign" || len(held.Attempts) != 2 {
				t.Fatalf("stopped step discarded or applied the owner's suggestion: %+v", held)
			}
			f.control(0, "reassign", &role)
			flow := f.flow()
			last := flow.Attempts[len(flow.Attempts)-1]
			if flow.Pending != nil || last.Role != role || last.Turn == current.Turn.ID || flow.Status != protocol.TeamFlowRunning {
				t.Fatalf("confirmed suggestion did not resume: %+v", flow)
			}
		})
	})
}
