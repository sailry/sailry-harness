package live

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowPublishedToolsKeepDockedTranscript(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{2}
	session := protocol.DefaultSession()
	session.ID, session.Revision = id, 1
	snapshot.Sessions = []protocol.Session{session}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	r.beginConversationFrame()
	r.conversationWatches[id] = func() {}
	r.conversationFeeds = map[protocol.SessionID]*conversationFeed{id: {}}
	publish := func(version uint64, text string) {
		page := cacheTestPage(id, 1, text)
		page.Revision = version
		state := client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Node: snapshot.Node, Page: page}}
		r.conversationCopies[id] = conversationCopy{ok: true, generation: version, state: state, prepared: r.prepareConversation(id, state, "en")}
		r.App.NotifySessionOn(snapshot.Node.String(), id.String())
	}
	publish(1, "First query")
	var history []string
	tools := &view.ConversationToolObserver{Names: []string{"database_query", "database_execute"}, Publish: func(h view.ConversationToolHistory) { history = append(history, h.Revision) }}
	dock := &windowDockedConversation{runtime: r, session: id, spec: view.ConversationSpec{Session: id, Tools: tools}, tools: newDockedToolObserver(t.Context(), *tools)}
	t.Cleanup(dock.close)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { dock.render(c) })
	}, 940, 760, "en")
	defer tt.Close()
	defer assertDockedDiagnostics(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("First query") {
		t.Fatalf("missing conversation: %q", tt.Texts())
	}
	start := len(tt.Remakes())
	for range 5 {
		r.App.NotifySessionOn(snapshot.Node.String(), id.String())
		tt.Frame()
	}
	for _, change := range tt.Remakes()[start:] {
		if change.Remade() && strings.Contains(change.At, "/conversation/transcript_list.go:") {
			t.Errorf("unchanged tool observer remade %d nodes at %s", change.Made, change.At)
		}
	}
	publish(2, "Revised query")
	tt.Frame()
	if !tt.HasText("Revised query") || tt.HasText("First query") || len(history) != 2 || history[0] != "1" || history[1] != "2" {
		t.Fatalf("missed update: %q history=%v", tt.Texts(), history)
	}
}
