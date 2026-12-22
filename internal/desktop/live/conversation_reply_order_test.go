package live

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConversationReplyOrderAcrossQuestions(t *testing.T) {
	id, node := protocol.SessionID{1}, protocol.NodeID{2}
	first, second, guide := protocol.TurnID{1}, protocol.TurnID{2}, protocol.TurnID{3}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	session := protocol.DefaultSession()
	session.ID, session.Revision = id, 1
	snapshot.Sessions = []protocol.Session{session}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	r.beginConversationFrame()
	r.conversationWatches[id] = func() {}
	feed := &conversationFeed{}
	r.conversationFeeds = map[protocol.SessionID]*conversationFeed{id: feed}
	m := &windowDockedConversation{runtime: r, session: id, spec: view.ConversationSpec{Session: id}}
	t.Cleanup(m.close)
	p := client.NewConversationProjection(node, id, 1)
	var previous *preparedConversation
	publish := func(update protocol.Update) {
		t.Helper()
		if got, err := p.Apply(1, update); err != nil || got != client.Applied {
			t.Fatalf("apply %s: %v %v", update.Kind, got, err)
		}
		previous = r.prepareConversationWith(id, client.ConversationState{Connected: true, Snapshot: *p.Snapshot()}, "en", previous)
		feed.latest.Store(previous)
		r.takeSessionUpdate(id)
	}
	text := func(s string) []protocol.ConversationPart {
		return []protocol.ConversationPart{{Kind: "text", Data: s}}
	}
	source := protocol.DefaultConversationSnapshot()
	source.Node, source.Page, source.Sequence = node, cacheTestPage(id, 1, "Question one"), 2
	source.Page.Entries[1].Parts = text("Answer one")
	publish(protocol.Update{Kind: "conversation_snapshot", Data: source})
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); m.render(c) }, 1024, 1300, "en")
	defer tt.Close()
	defer assertDockedDiagnostics(t, tt)
	check := func(want ...string) {
		t.Helper()
		for frame := range 2 {
			tt.Frame()
			var bottom float32
			all := strings.Join(tt.Texts(), "\n")
			if strings.Count(all, "Answer ") != strings.Count(strings.Join(want, "\n"), "Answer ") {
				t.Fatalf("frame %d retained an unexpected answer: %q", frame, tt.Texts())
			}
			for _, s := range want {
				b, ok := tt.Find(s)
				if !ok || b.Y < bottom || strings.Count(all, s) != 1 {
					t.Fatalf("frame %d missing, repeated or misplaced %q: %q", frame, s, tt.Texts())
				}
				bottom = b.Y + b.H
			}
		}
	}
	check("Question one", "Answer one")

	source.Sequence++
	source.Page.Runs = append(source.Page.Runs, protocol.ConversationRun{Turn: second, Session: id, Sequence: 2, Revision: 1, Kind: "task", Status: "running", StartedMs: new(int64(2000))})
	source.Page.Entries = append(source.Page.Entries, protocol.ConversationEntry{Turn: second, Sequence: 3, ID: "second", Author: "user", Parts: text("Question two")})
	publish(protocol.Update{Kind: "conversation_snapshot", Data: source})
	check("Question one", "Answer one", "Question two")

	frame := func(seq uint64, kind string, data any) protocol.Update {
		return protocol.Update{Kind: "conversation_frame", Data: protocol.ConversationFrame{
			Node: node, Session: id, Sequence: seq, Change: protocol.ConversationChange{Kind: kind, Data: data},
		}}
	}
	delta := func(seq uint64, turn protocol.TurnID, s string) protocol.Update {
		return frame(seq, "delta", protocol.ConversationDraft{ID: "draft", Turn: turn, Author: "assistant", Parts: text(s)})
	}
	if got, err := p.Apply(1, delta(2, first, "Answer one")); got != client.Ignored || err != nil {
		t.Fatalf("late frame: %v %v", got, err)
	}
	if got, err := p.Apply(1, delta(4, first, "Answer one")); got != client.Ignored || err == nil {
		t.Fatalf("draft for finished turn: %v %v", got, err)
	}
	publish(delta(4, second, "Answer two"))
	check("Question one", "Answer one", "Question two", "Answer two")
	// A replacement snapshot can correct the draft without changing its ID or length.
	source = *p.Snapshot()
	source.Sequence++
	source.Drafts[0].Parts = text("Answer new")
	publish(protocol.Update{Kind: "conversation_snapshot", Data: source})
	check("Question one", "Answer one", "Question two", "Answer new")

	source.Sequence++
	source.Drafts = nil
	source.Page.Runs = append(source.Page.Runs, protocol.ConversationRun{Turn: guide, Session: id, Sequence: 3, Revision: 1, Kind: "task", Status: "completed", Joined: &second, Guidance: &second})
	source.Page.Entries = append(source.Page.Entries,
		protocol.ConversationEntry{Turn: second, Sequence: 4, ID: "draft", Author: "assistant", Parts: text("Answer new")},
		protocol.ConversationEntry{Turn: guide, Sequence: 5, ID: "third", Author: "user", Parts: text("Question three")})
	publish(protocol.Update{Kind: "conversation_snapshot", Data: source})
	check("Question one", "Answer one", "Question two", "Answer new", "Question three")
	source.Sequence++
	source.Drafts = []protocol.ConversationDraft{{ID: "after", Turn: second, Author: "assistant", Parts: text("Answer three")}}
	publish(protocol.Update{Kind: "conversation_snapshot", Data: source})
	check("Question one", "Answer one", "Question two", "Answer new", "Question three", "Answer three")

	// The final entry replaces the draft in place, including on the first visible frame.
	publish(frame(source.Sequence+1, "entry", protocol.ConversationEntry{
		Turn: second, Sequence: 6, ID: "after", Author: "assistant", Parts: text("Answer final"),
	}))
	check("Question one", "Answer one", "Question two", "Answer new", "Question three", "Answer final")
}
