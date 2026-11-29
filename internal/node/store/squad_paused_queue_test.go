package store

import (
	"github.com/sailry/sailry-harness/internal/protocol"
	"testing"
)

func TestSquadHandoffPreservesQueuePauseAndOrder(t *testing.T) {
	t.Parallel()
	withSquadWork(t, nil, func(f *squadWorkFixture) {
		f.finish(f.claim(), true)
		f.finish(f.claim(), true)
		review := f.claim()
		session := review.Session
		followup := f.command("queue_turn", &protocol.CommandQueueTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, AutoStart: true, Message: protocol.ConversationInput{Text: "Later message."}}).Data.(protocol.QueuedTurn)
		queue, err := ReadQueue(f.ctx, f.db, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		f.command("set_queue_paused", &protocol.CommandSetQueuePausedPayload{Session: session.ID, ExpectedRevision: queue.Revision, Paused: true})
		f.finish(review, true)
		flow := f.flow()
		next := flow.Attempts[len(flow.Attempts)-1].Turn
		queue, err = ReadQueue(f.ctx, f.db, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !flow.QueuePaused || !queue.Paused || len(queue.Items) != 2 || queue.Items[0].Turn != next || queue.Items[1].Turn != followup.ID {
			t.Fatalf("handoff resumed or reordered the user's queue: %+v", queue)
		}
		if inv, _, err := ClaimNext(f.ctx, f.db, f.now); err != nil || inv != nil {
			t.Fatalf("paused queue executed work: %+v, %v", inv, err)
		}
		f.command("set_queue_paused", &protocol.CommandSetQueuePausedPayload{Session: session.ID, ExpectedRevision: queue.Revision, Paused: false})
		if f.flow().QueuePaused {
			t.Fatal("resuming left the flow paused")
		}
		inv, _, err := ClaimNext(f.ctx, f.db, f.now)
		if err != nil || inv == nil || inv.Turn.ID != next {
			t.Fatalf("resuming did not run squad first: %+v, %v", inv, err)
		}
		if err := queueFixtureInput(f.ctx, f.db, session.ID, next, f.now); err != nil {
			t.Fatal(err)
		}
		f.finish(inv, true)
		inv, _, err = ClaimNext(f.ctx, f.db, f.now)
		if err != nil || inv == nil || inv.Turn.ID != followup.ID {
			t.Fatalf("later user message did not resume: %+v, %v", inv, err)
		}
	})
}
