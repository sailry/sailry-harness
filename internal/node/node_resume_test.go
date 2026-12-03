package node

import (
	"database/sql"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNodeResumeSubscriptionCatchUpAndInvalidation(t *testing.T) {
	t.Parallel()
	node := nodeFixture(t)
	ctx := t.Context()

	// Create an initial event so cursor > 0.
	var baseCursor uint64
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owner := store.WithUser(ctx, local)
		recorded, err := store.RecordEvents(owner, db, node.ID(), []protocol.Event{{Kind: "cursor"}})
		if err != nil {
			return err
		}
		baseCursor = recorded[len(recorded)-1].Cursor
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Resume at head (0 missed events) returns empty events batch without full snapshot.
	sub0, err := node.Subscribe(ctx, node.ID(), protocol.Topic{
		Kind: "node_resume",
		Data: protocol.NodeResumeTopic{Cursor: baseCursor},
	})
	if err != nil {
		t.Fatalf("Subscribe node_resume at head: %v", err)
	}
	u0, err := sub0.Next(ctx)
	_ = sub0.Close()
	if err != nil {
		t.Fatalf("Next at head: %v", err)
	}
	if u0.Kind != "events" {
		t.Fatalf("expected events update at head, got %q", u0.Kind)
	}
	if batch := u0.Data.(protocol.UpdateEventsPayload).Events; len(batch) != 0 {
		t.Fatalf("expected 0 missed events, got %d", len(batch))
	}

	// 2. Record 3 events while offline, then resume from baseCursor -> 1 batched events frame.
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owner := store.WithUser(ctx, local)
		_, err = store.RecordEvents(owner, db, node.ID(), []protocol.Event{
			{Kind: "cursor"},
			{Kind: "cursor"},
			{Kind: "cursor"},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sub1, err := node.Subscribe(ctx, node.ID(), protocol.Topic{
		Kind: "node_resume",
		Data: protocol.NodeResumeTopic{Cursor: baseCursor},
	})
	if err != nil {
		t.Fatalf("Subscribe node_resume with delta: %v", err)
	}
	u1, err := sub1.Next(ctx)
	_ = sub1.Close()
	if err != nil {
		t.Fatalf("Next with delta: %v", err)
	}
	if u1.Kind != "events" {
		t.Fatalf("expected batched events update, got %q", u1.Kind)
	}
	if batch := u1.Data.(protocol.UpdateEventsPayload).Events; len(batch) != 3 {
		t.Fatalf("expected 3 batched events, got %d", len(batch))
	}

	// 3. Record a project_changed event (audience=reset -> projection_invalidated):
	// resume from baseCursor MUST fall back to a full filtered snapshot.
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owner := store.WithUser(ctx, local)
		_, err = store.RecordEvents(owner, db, node.ID(), []protocol.Event{
			{Kind: "project_changed", Data: protocol.DefaultProject()},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sub2, err := node.Subscribe(ctx, node.ID(), protocol.Topic{
		Kind: "node_resume",
		Data: protocol.NodeResumeTopic{Cursor: baseCursor},
	})
	if err != nil {
		t.Fatalf("Subscribe node_resume after invalidation: %v", err)
	}
	u2, err := sub2.Next(ctx)
	_ = sub2.Close()
	if err != nil {
		t.Fatalf("Next after invalidation: %v", err)
	}
	if u2.Kind != "snapshot" {
		t.Fatalf("expected full snapshot fallback after project_changed, got %q", u2.Kind)
	}
}
