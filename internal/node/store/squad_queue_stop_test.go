package store

import (
	"github.com/sailry/sailry-harness/internal/protocol"
	"testing"
)

func TestSquadQueuedStopSettlesFlow(t *testing.T) {
	for _, kind := range []string{"remove_queued_turn", "stop_turn"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			withSquadWork(t, nil, func(f *squadWorkFixture) {
				f.finish(f.claim(), true)
				if _, err := RecoverRuns(f.ctx, f.db, f.now); err != nil {
					t.Fatal(err)
				}
				queued := f.flow()
				turn := queued.Attempts[len(queued.Attempts)-1].Turn
				queue, item, err := queueFixtureItem(f.ctx, f.db, queued.Session, turn)
				if err != nil || !queue.Paused || item == nil {
					t.Fatalf("restart did not hold next step: %v, %v", queue, err)
				}
				if kind == "remove_queued_turn" {
					f.command(kind, &protocol.CommandRemoveQueuedTurnPayload{Turn: turn, ExpectedRevision: item.Revision})
				} else {
					f.command(kind, &protocol.CommandStopTurnPayload{Turn: turn})
				}
				stopped := f.flow()
				if stopped.Status != protocol.TeamFlowAwaitingDecision || stopped.Attempts[len(stopped.Attempts)-1].Status != "failed" {
					t.Fatalf("cancelled queued step still owns flow: %+v", stopped)
				}
				f.command(protocol.ControlTeamFlow, &protocol.CommandControlTeamFlowPayload{Session: stopped.Session, Turn: stopped.Turn, Action: "retry", Step: stopped.Current, ExpectedRevision: stopped.Revision})
				retry := f.flow()
				if retry.Status != protocol.TeamFlowRunning || retry.Current != queued.Current || retry.Attempts[len(retry.Attempts)-1].Turn == turn {
					t.Fatalf("retry did not admit a replacement: %+v", retry)
				}
			})
		})
	}
}
