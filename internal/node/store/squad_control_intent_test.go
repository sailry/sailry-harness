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

func TestRejectedSquadReviewWaitsForSkippedRework(t *testing.T) {
	t.Parallel()
	withSquadWork(t, nil, func(f *squadWorkFixture) {
		f.control(0, "skip", nil)
		f.finish(f.claim(), true)
		review := f.flow()
		if review.Current != 1 || !slices.Equal(review.SkipSteps, []int{0}) {
			t.Fatalf("expected review after skipped implementation: %+v", review)
		}
		f.finish(f.claim(), false)
		held := f.flow()
		last := held.Attempts[len(held.Attempts)-1]
		if held.Status != protocol.TeamFlowAwaitingDecision || held.Current != review.Current || held.Round != review.Round ||
			len(held.Attempts) != len(review.Attempts) || last.Status != "rejected" || last.Result != "Step evidence." {
			t.Fatalf("review started a round without implementation: %+v", held)
		}
		if inv, _, err := ClaimNext(f.ctx, f.db, f.now); err != nil || inv != nil {
			t.Fatalf("work ran while waiting for the owner's decision: %+v, %v", inv, err)
		}
		f.control(0, "retry", nil)
		impl := f.flow()
		if impl.Status != protocol.TeamFlowRunning || impl.Current != 0 || len(impl.SkipSteps) != 0 {
			t.Fatalf("explicit retry did not restore implementation: %+v", impl)
		}
		inv, _, err := ClaimNext(f.ctx, f.db, f.now)
		if err != nil || inv == nil || inv.Turn.ID != impl.Attempts[len(impl.Attempts)-1].Turn {
			t.Fatalf("implementation did not run: %+v, %v", inv, err)
		}
	})
}
