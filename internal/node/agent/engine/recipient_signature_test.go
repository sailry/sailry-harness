package engine

import (
	"database/sql"
	"maps"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type replySignature struct{ author, speaker string }

func observeAddressedReply(f *engineFixture, session protocol.SessionID) link.Subscription {
	f.t.Helper()
	reservation := f.r.feed.Reserve(session, f.ctx.Done())
	f.t.Cleanup(func() { _ = reservation.Close() })
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Page.Session = session
	return reservation.Subscribe(snapshot)
}

func replyPartText(part protocol.ConversationPart) (string, bool) {
	if part.Kind != "text" {
		return "", false
	}
	switch value := part.Data.(type) {
	case string:
		return value, true
	case *string:
		if value != nil {
			return *value, true
		}
	}
	return "", false
}

func checkAddressedReply(f *engineFixture, turn protocol.QueuedTurn, stream link.Subscription, want map[string]replySignature, signedDraft bool) {
	f.t.Helper()
	collect := func(entry protocol.ConversationEntry, out map[string]replySignature) {
		if entry.Turn != turn.ID {
			return
		}
		if entry.Author == "user" {
			if entry.Speaker != "" {
				f.t.Errorf("user entry signed by %q", entry.Speaker)
			}
			return
		}
		for _, part := range entry.Parts {
			if content, ok := replyPartText(part); ok {
				out[content] = replySignature{entry.Author, entry.Speaker}
			}
		}
	}
	next := func() protocol.Update {
		f.t.Helper()
		update, err := stream.Next(f.ctx)
		if err != nil {
			f.t.Fatal(err)
		}
		return update
	}
	if update := next(); update.Kind != "conversation_snapshot" {
		f.t.Fatalf("expected the initial snapshot, got %s", update.Kind)
	}
	live := map[string]replySignature{}
	seenDraft := false
	for {
		update := next()
		frame, ok := update.Data.(*protocol.ConversationFrame)
		if !ok {
			f.t.Fatalf("expected a conversation frame, got %s", update.Kind)
		}
		switch value := frame.Change.Data.(type) {
		case *protocol.ConversationDraft:
			if value.Turn == turn.ID && value.Speaker != "" {
				seenDraft = true
				for _, part := range value.Parts {
					if content, ok := replyPartText(part); ok && want[content] != (replySignature{value.Author, value.Speaker}) {
						f.t.Errorf("draft %q has unexpected signature %q", content, value.Speaker)
					}
				}
			}
		case *protocol.ConversationEntry:
			collect(*value, live)
		case *protocol.ConversationRun:
			if value.Turn == turn.ID && value.Status == protocol.ConversationStatusCompleted {
				goto completed
			}
		}
	}
completed:
	if seenDraft != signedDraft || !maps.Equal(live, want) {
		f.t.Errorf("live replies = %v (signed draft %v), want %v (signed draft %v)", live, seenDraft, want, signedDraft)
	}
	history := map[string]replySignature{}
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		value, err := store.ReadConversation(f.ctx, db, turn.Session, nil, 20)
		if err != nil {
			return err
		}
		for _, entry := range value.Page.Entries {
			collect(entry, history)
		}
		return nil
	}); err != nil {
		f.t.Fatal(err)
	}
	if !maps.Equal(history, want) {
		f.t.Errorf("historical replies = %v, want %v", history, want)
	}
}
