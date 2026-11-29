package store

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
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
				inv, _, err := ClaimNext(f.ctx, f.db, f.now)
				if err != nil || inv == nil || inv.Turn.ID != retry.Attempts[len(retry.Attempts)-1].Turn {
					t.Fatalf("retry did not run after restart: %+v, %v", inv, err)
				}
			})
		})
	}
}

func TestSquadRetryAfterStopHonorsExplicitQueuePause(t *testing.T) {
	for _, pause := range []string{"none", "before stop", "after stop"} {
		t.Run(pause, func(t *testing.T) {
			t.Parallel()
			withSquadWork(t, nil, func(f *squadWorkFixture) {
				f.finish(f.claim(), true)
				member := f.claim()
				setPaused := func(paused bool) {
					t.Helper()
					queue, err := ReadQueue(f.ctx, f.db, member.Session.ID)
					if err != nil {
						t.Fatal(err)
					}
					f.command("set_queue_paused", &protocol.CommandSetQueuePausedPayload{Session: member.Session.ID, ExpectedRevision: queue.Revision, Paused: paused})
				}
				if pause == "before stop" {
					setPaused(true)
				}
				f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: member.Turn.ID})
				if _, _, err := FinishTurn(f.ctx, f.db, member.Turn.ID, protocol.ConversationStatusCancelled, nil, f.now); err != nil {
					t.Fatal(err)
				}
				if pause == "after stop" {
					setPaused(true)
				}
				stopped := f.flow()
				f.command(protocol.ControlTeamFlow, &protocol.CommandControlTeamFlowPayload{Session: stopped.Session, Turn: stopped.Turn, ExpectedRevision: stopped.Revision, Step: stopped.Current, Action: "retry"})
				retry := f.flow()
				if retry.Status != protocol.TeamFlowRunning || retry.QueuePaused != (pause != "none") {
					t.Fatalf("retry queue state: %+v", retry)
				}
				if pause != "none" {
					queue, err := ReadQueue(f.ctx, f.db, retry.Session)
					if err != nil || queue.PauseReason == nil || *queue.PauseReason != protocol.ConversationQueuePauseUser {
						t.Fatalf("lost explicit queue pause: %+v, %v", queue, err)
					}
					if inv, _, err := ClaimNext(f.ctx, f.db, f.now); err != nil || inv != nil {
						t.Fatalf("explicitly paused queue ran: %+v, %v", inv, err)
					}
					setPaused(false)
				}
				inv, _, err := ClaimNext(f.ctx, f.db, f.now)
				if err != nil || inv == nil || inv.Turn.ID != retry.Attempts[len(retry.Attempts)-1].Turn || inv.Turn.ID == member.Turn.ID {
					t.Fatalf("replacement did not execute: %+v, %v", inv, err)
				}
			})
		})
	}
}
