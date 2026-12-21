package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMessages(t *testing.T) {
	view := Object{"connected": true,
		"snapshot": Object{"page": Object{"session": "chat", "entries": []Object{{"id": "e", "speaker": "Bot"}},
			"runs": []Object{{"turn": "main", "status": "running", "long_task": true}, {"turn": "joined", "joined": "main"}}}},
		"timeline": []any{"main"},
		"calls": []Object{
			{"turn": "main", "name": "hidden", "hidden": true}, {"turn": "main", "name": "shell", "source": Object{"entry": "tool", "index": 2}},
			{"turn": "main", "progress": Object{"steps": []Object{{"description": "old"}}}},
			{"turn": "main", "progress": Object{"steps": []Object{{"description": "one", "state": "completed"}, {"description": "two", "state": "in_progress"}}}},
		},
		"segments": Object{"main": []Object{
			{"inputs": []Object{{"turn": "main", "message": Object{"text": "start"}}},
				"rows": []Object{{"source": Object{"entry": "e"}, "part": Object{"kind": "text", "data": "response"}}}},
			{"inputs": []Object{{"turn": "joined", "message": Object{"text": "clarification"}}},
				"rows": []Object{{"part": Object{"kind": "thinking", "data": "hidden"}}, {"draft": true, "part": Object{"kind": "text", "data": "in progress"}}}},
		}},
	}
	messages := Messages(view)
	if len(messages) != 4 || !messages[0].User || messages[1].Author != "Bot" || messages[2].Text != "clarification" {
		t.Fatalf("timeline %#v", messages)
	}
	last := messages[3]
	if !last.LongTask || !last.Running || last.Turn != "main" || last.Text != "in progress" || !slices.Equal(last.Tools, []string{"shell"}) || !slices.Equal(last.Steps, []Step{{"one", "completed"}, {"two", "in_progress"}}) || last.Completed != 1 {
		t.Fatalf("last %#v", last)
	}
	if len(last.Calls) != 1 || ObjectAt(last.Calls[0], "source")["entry"] != "tool" || messages[1].Running || messages[1].LongTask {
		t.Fatalf("status must belong to the latest response only: %#v", messages)
	}
}

// Feed a real Client observer without a live model or network connection.
type conversationFeed chan protocol.Update

func (conversationFeed) Open(context.Context, protocol.NodeID, protocol.StreamID) (link.Stream, error) {
	return nil, errors.New("unexpected stream")
}
func (conversationFeed) Dispatch(context.Context, protocol.NodeID, protocol.Request) (link.Admission, error) {
	return link.Admission{}, errors.New("unexpected command")
}
func (f conversationFeed) Subscribe(_ context.Context, _ protocol.NodeID, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind != "conversation" {
		return nil, errors.New("unexpected topic")
	}
	return f, nil
}
func (f conversationFeed) Next(ctx context.Context) (protocol.Update, error) {
	select {
	case v := <-f:
		return v, nil
	case <-ctx.Done():
		return protocol.Update{}, ctx.Err()
	}
}
func (conversationFeed) Close() error { return nil }

func TestObservedMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	feed := make(conversationFeed, 1)
	node, session, turn := protocol.NodeID{1}, protocol.SessionID{1}, protocol.TurnID{1}
	c := client.New(link.NewLocal(node, protocol.NodeID{2}, feed))
	defer c.Close()
	observer, err := c.WatchConversationView(ctx, session, client.ConversationViewOptions{Recent: true})
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = node, 2
	snapshot.Page.Session, snapshot.Page.Revision = session, 1
	snapshot.Page.Runs = []protocol.ConversationRun{{Turn: turn, Sequence: 1, Session: session, Worktree: protocol.WorktreeID{1}, Status: "completed", Kind: "task", Revision: 1}}
	snapshot.Page.Entries = []protocol.ConversationEntry{
		{Turn: turn, ID: "input", Sequence: 1, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Hello"}}},
		{Turn: turn, ID: "output", Sequence: 2, Author: "assistant", Speaker: "Agent", Parts: []protocol.ConversationPart{{Kind: "text", Data: "First "}, {Kind: "text", Data: "response"}}},
	}
	// Keep the real observer in the loop. Flutter and Go read the same
	// segment projection; a typed protocol fixture catches bridge shape drift.
	next := protocol.TurnID{2}
	snapshot.Page.Runs = append(snapshot.Page.Runs, protocol.ConversationRun{Turn: next, Sequence: 2, Session: session, Worktree: protocol.WorktreeID{1}, Status: "completed", Kind: "task", Revision: 2, LongTask: true})
	file := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{Name: "notes.txt", MediaType: "text/plain"}}
	image := protocol.ConversationImage{Entry: "generated", Part: 1, Index: 2, Attachment: protocol.Attachment{ID: protocol.AttachmentID{2}, Spec: protocol.AttachmentSpec{Name: "render.png", MediaType: "image/png"}}}
	snapshot.Page.Entries = append(snapshot.Page.Entries,
		protocol.ConversationEntry{Turn: next, ID: "external", Sequence: 3, Author: "user", ExternalSender: &protocol.ConversationExternalSender{Name: "Guest"}, Parts: []protocol.ConversationPart{{Kind: "attachment", Data: file}}},
		protocol.ConversationEntry{Turn: next, ID: image.Entry, Sequence: 4, Author: "assistant", Speaker: "Artist", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Result"}, {Kind: "image", Data: image}}},
	)
	feed <- protocol.Update{Kind: "conversation_snapshot", Data: snapshot}
	for {
		body, err := observer.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var view Object
		if err := json.Unmarshal(body, &view); err != nil {
			t.Fatal(err)
		}
		if view["snapshot"] == nil {
			continue
		}
		messages := Messages(view)
		if len(messages) != 5 || !messages[0].User || messages[0].Text != "Hello" || messages[1].Text != "First response" || messages[1].Author != "Agent" {
			t.Fatalf("observed messages %#v", messages)
		}
		sender, picture := messages[2], messages[4]
		if sender.User || sender.Author != "Guest" || sender.Text != "" || len(sender.Files) != 1 || sender.Files[0].Name() != "notes.txt" || sender.Files[0].Image != nil || sender.Files[0].Item["id"] != file.ID.String() {
			t.Fatalf("external sender and file: %#v", sender)
		}
		if picture.Author != "Artist" || picture.Text != "" || !picture.LongTask || picture.Running || len(picture.Files) != 1 || picture.Files[0].MediaType() != "image/png" {
			t.Fatalf("generated image: %#v", picture)
		}
		if ref := picture.Files[0].Image; ref["entry"] != image.Entry || ref["part"] != float64(1) || ref["index"] != float64(2) || ObjectAt(ref, "attachment")["id"] != image.Attachment.ID.String() {
			t.Fatalf("missing session image reference: %#v", ref)
		}
		break
	}
}

func TestQueueProjection(t *testing.T) {
	view := Object{
		"snapshot": Object{"page": Object{
			"runs":  []Object{{"turn": "a", "status": "queued"}, {"turn": "b", "status": "queued"}, {"turn": "c", "status": "queued", "turn_origin": Object{}}},
			"queue": Object{"items": []Object{{"turn": "b", "kind": "task", "preview": "second"}, {"turn": "a", "kind": "task", "preview": "first", "truncated": true}, {"turn": "c", "kind": "task", "preview": "automated"}}},
		}},
		"timeline": []any{"a", "b", "c"},
		"segments": Object{"a": []Object{{"inputs": []Object{{"message": Object{"text": "already queued"}}}}}},
	}
	got := Messages(view)
	if len(got) != 2 || !got[0].Queued || got[0].Text != "second" || got[1].Text != "first…" {
		t.Fatalf("queue %#v", got)
	}
}

func TestJoinedInputReplacesOnlyItsOwnQueueEntry(t *testing.T) {
	view := Object{
		"snapshot": Object{"page": Object{
			"runs":  []Object{{"turn": "main", "status": "completed"}, {"turn": "next", "status": "queued"}},
			"queue": Object{"items": []Object{{"turn": "next", "kind": "task", "preview": "same"}, {"turn": "later", "kind": "task", "preview": "same"}}},
		}},
		"timeline": []any{"main"},
		"segments": Object{"main": []Object{
			{"inputs": []Object{{"message": Object{"text": "same"}}}, "rows": []Object{{"part": Object{"kind": "text", "data": "reply"}}}},
			{"inputs": []Object{{"turn": "next", "message": Object{"text": "same"}}}},
		}},
	}
	for _, got := range [][]Message{Messages(view), ConciseMessages(view)} {
		if len(got) != 4 || got[0].Submission() != "main" || got[1].Text != "reply" || got[1].Submission() != "" || got[2].Submission() != "next" || got[2].Turn != "main" || got[2].Queued || !got[3].Queued || got[3].Submission() != "later" {
			t.Fatalf("joined input duplicated or reordered: %#v", got)
		}
	}
}

func TestClaimedQueueEntryAppearsOnlyOnce(t *testing.T) {
	file := Object{"spec": Object{"name": "notes.txt", "media_type": "text/plain"}}
	item := Object{"kind": "task", "turn": "next", "revision": json.Number("9007199254740993"), "attachments": []Object{file}}
	run := Object{"turn": "next", "status": "queued"}
	view := Object{
		"snapshot": Object{"page": Object{
			"runs":  []Object{run},
			"queue": Object{"items": []Object{item, {"kind": "task", "notice": true, "turn": "hidden", "preview": "notice"}}},
		}},
		"timeline": []any{"next"},
		"segments": Object{"next": []Object{{"inputs": []Object{{"message": Object{}, "attachments": []Object{file}}}}}},
	}
	pending := Messages(view)
	if len(pending) != 1 || !pending[0].Queued || pending[0].QueueItem["revision"] != item["revision"] || len(pending[0].Files) != 1 {
		t.Fatalf("queued attachment: %#v", pending)
	}
	run["status"], run["long_task"] = "stopping", true
	active := Messages(view)
	if len(active) != 2 || active[0].Queued || active[0].QueueItem != nil || !active[0].User || len(active[0].Files) != 1 || !active[1].Running || !active[1].LongTask {
		t.Fatalf("claimed attachment and active status: %#v", active)
	}
	run["status"] = "failed"
	run["error"] = Object{"message": "offline"}
	failed := Messages(view)
	if len(failed) != 2 || failed[1].Running || failed[1].Text != "offline" || failed[1].Turn != "next" {
		t.Fatalf("settled failure: %#v", failed)
	}
}
