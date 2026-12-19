package node

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOpeningPreviewDoesNotWaitForPublication(t *testing.T) {
	n := nodeFixture(t)
	id := sessionFixture(t, n).ID
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	// The subscription is still waiting to reserve its stream. A display-only
	// read must be able to return the last committed page independently.
	unlock := n.agent.LockPublication()
	defer unlock()
	request := protocol.NewRequest(n.ID(), protocol.Command{Kind: "read_conversation", Data: &protocol.CommandReadConversationPayload{Session: id, Limit: 3, OpeningPreview: true}})
	accepted, err := n.Dispatch(ctx, n.ID(), request)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case response := <-accepted.Completion:
		h, ok := response.Output.Data.(protocol.ConversationHistory)
		if response.Fault != nil || !ok || h.Page.Session != id || h.Sequence != 0 || h.Page.NextBefore != nil {
			t.Fatalf("invalid preview: %v, %T, sequence %d", response.Fault, response.Output.Data, h.Sequence)
		}
	case <-ctx.Done():
		t.Fatal("preview queued behind the live subscription")
	}
}

func TestConversationOpeningDoesNotBlockAnother(t *testing.T) {
	n := nodeFixture(t)
	a, b := sessionFixture(t, n).ID, sessionFixture(t, n).ID
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pinned, resume := make(chan struct{}), make(chan struct{})
	type result struct {
		s   link.Subscription
		err error
	}
	first, second := make(chan result, 1), make(chan result, 1)
	go func() {
		s, err := n.openConversationStream(ctx, a, func(ctx context.Context, db *sql.Conn, id protocol.SessionID, drafts []protocol.ConversationDraft) (protocol.ConversationSnapshot, error) {
			close(pinned)
			select {
			case <-ctx.Done():
				return protocol.ConversationSnapshot{}, ctx.Err()
			case <-resume:
			}
			return store.ReadOpeningConversationSnapshot(ctx, db, id, drafts)
		})
		first <- result{s, err}
	}()
	select {
	case <-pinned:
	case r := <-first:
		t.Fatal("opening failed before pin", r.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() {
		s, err := n.subscribeConversation(ctx, b)
		second <- result{s, err}
	}()
	var other result
	select {
	case other = <-second:
	case <-time.After(2 * time.Second):
		close(resume)
		for _, r := range []result{<-first, <-second} {
			if r.s != nil {
				_ = r.s.Close()
			}
		}
		t.Fatal("B waited for A's history reader")
	}
	if other.err != nil {
		t.Fatal(other.err)
	}
	defer other.s.Close()
	initial, err := other.s.Next(ctx)
	if err != nil || initial.Data.(protocol.ConversationSnapshot).Page.Session != b {
		t.Fatal("wrong second snapshot", err)
	}
	unlock := n.agent.LockPublication()
	n.feed.Publish(a, protocol.ConversationChange{Kind: "statistics_failed", Data: protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "fixture"}})
	unlock()
	close(resume)
	slow := <-first
	if slow.err != nil {
		t.Fatal(slow.err)
	}
	defer slow.s.Close()
	initial, err = slow.s.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap := initial.Data.(protocol.ConversationSnapshot)
	if snap.Page.Session != a {
		t.Fatal("wrong first snapshot")
	}
	for seq := snap.Sequence + 1; ; seq++ {
		update, err := slow.s.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		frame := update.Data.(*protocol.ConversationFrame)
		if frame.Sequence != seq {
			t.Fatal("lost concurrent frame", frame.Sequence, seq)
		}
		if frame.Change.Kind == "statistics_failed" {
			if fault, ok := frame.Change.Data.(*protocol.Fault); !ok || fault.Message != "fixture" {
				t.Fatal("unexpected statistics failure")
			}
			break
		}
		if frame.Change.Kind != "statistics" {
			t.Fatal("unexpected queued change", frame.Change.Kind)
		}
	}
}
