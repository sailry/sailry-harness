package live

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func assertDockedDiagnostics(t *testing.T, tester *ui.Tester) {
	t.Helper()
	reads, writes := tester.Untracked(), tester.OwnedWrites()
	static, stores := tester.StaticEffects(), tester.StoreWrites()
	if len(reads)+len(writes)+len(static)+len(stores) != 0 {
		t.Errorf("docked conversation diagnostics: untracked=%v owned=%v static=%v store=%v", reads, writes, static, stores)
	}
}

func TestWindowDockedSessionDeliveryIsSlotLocal(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{2}
	session := protocol.DefaultSession()
	session.ID, session.Revision = id, 1
	snapshot.Sessions = []protocol.Session{session}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	r.beginConversationFrame()
	r.conversationWatches[id] = func() {}
	publish := func(generation byte, text string) {
		page := cacheTestPage(id, generation, text)
		page.Revision = uint64(generation)
		state := client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Node: snapshot.Node, Page: page}}
		r.conversationCopies[id] = conversationCopy{ok: true, generation: uint64(generation), state: state}
		r.App.NotifySessionOn(snapshot.Node.String(), id.String())
	}
	publish(1, "Original transcript")
	newDock := func(readOnly bool) *windowDockedConversation {
		m := &windowDockedConversation{runtime: r, session: id, readOnlyHistory: readOnly, spec: view.ConversationSpec{Session: id, ReadOnly: readOnly}}
		t.Cleanup(m.close)
		return m
	}
	left, right, history, editor := newDock(false), newDock(false), newDock(true), newDock(false)
	left.spec.ReplyFooter = func(*ui.Context, string, bool) { ui.Text("Left footer") }
	right.spec.ReplyFooter = func(*ui.Context, string, bool) { ui.Text("Right footer") }
	var observed []string
	left.spec.Tools = &view.ConversationToolObserver{Publish: func(h view.ConversationToolHistory) { observed = append(observed, h.Revision) }}
	left.tools = newDockedToolObserver(t.Context(), *left.spec.Tools)
	visible := ui.NewSignal(true)
	mainSession := &conversation.Session{ReadOnly: true}
	mainTurns := []conversation.Turn{{ID: "only-main", User: "Independent main pane", InputOnly: true}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(style.Size(style.Fill)).Children(func() {
			pane := func(render func()) {
				ui.Column().Style(style.Grow(1), style.Width(0), style.Height(style.Fill)).Children(render)
			}
			pane(func() {
				conversation.View(c, r.App.Messages, id.String(), mainTurns, mainSession, dockedHistoryActions{current: func() bool { return false }})
			})
			ui.Show(visible, func() { pane(func() { left.render(c) }) })
			pane(func() { right.render(c) })
			pane(func() { history.render(c) })
			pane(func() { editor.renderSurface(c, true) })
		})
	}, 2400, 720, "en")
	defer tester.Close()
	defer assertDockedDiagnostics(t, tester)
	check := func(text string, want int) {
		t.Helper()
		tester.Frame()
		tester.Frame()
		count := 0
		for _, label := range tester.Texts() {
			if label == text {
				count++
			}
		}
		if !tester.HasText("Independent main pane") || count != want || tester.HasText("Left footer") != visible.Peek() || !tester.HasText("Right footer") {
			t.Fatalf("expected main and %d docked copies of %q: %v", want, text, tester.Texts())
		}
	}
	check("Original transcript", 3)
	// Exercise just the mounted feed, with no global frame reconciliation.
	publish(2, "Updated transcript")
	check("Updated transcript", 3)
	r.App.NotifySession(id.String())
	check("Updated transcript", 3)
	visible.Set(false)
	tester.Frame()
	publish(3, "Surviving transcript")
	check("Surviving transcript", 2)
	if len(observed) != 2 || observed[0] != "1" || observed[1] != "2" {
		t.Fatalf("tool observer duplicated, missed or outlived its feed: %v", observed)
	}
}

func TestWindowDockedMarkdownBlocksStayOnWritableMount(t *testing.T) {
	id := protocol.SessionID{1}
	target := &viewmodel.Conversation{ID: id.String()}
	mounted := &windowDockedConversation{session: id, spec: view.ConversationSpec{
		MarkdownBlocks: map[string]func(*ui.Context, string, string) bool{
			"probe": func(*ui.Context, string, string) bool { return true },
		},
	}}
	display := mounted.dockedDisplay(nil, ui.Element{}, target, nil)
	if display.Session.MarkdownBlocks["probe"] == nil || target.Session.MarkdownBlocks != nil {
		t.Fatal("mount-specific renderer absent or leaked into the shared transcript")
	}
	// A writable main transcript may already have a default reply sender.
	target.Session.MarkdownBlocks = display.Session.MarkdownBlocks
	mounted.readOnlyHistory = true
	if mounted.dockedDisplay(nil, ui.Element{}, target, nil).Session.MarkdownBlocks != nil {
		t.Fatal("history inherited writable actions")
	}
	mounted.readOnlyHistory = false
	target.Session.ReadOnly = true
	if mounted.dockedDisplay(nil, ui.Element{}, target, nil).Session.MarkdownBlocks != nil {
		t.Fatal("read-only transcript inherited writable actions")
	}
}

func TestWindowDockedBindsToolResultsBeforeFirstCard(t *testing.T) {
	id := protocol.SessionID{1}
	tools := &view.ConversationToolObserver{
		Publish: func(view.ConversationToolHistory) {},
		Present: func(view.ConversationToolCall) *view.ActionCard {
			return &view.ActionCard{Body: func(*ui.Context) { ui.Text("First card") }}
		},
	}
	mounted := &windowDockedConversation{session: id, spec: view.ConversationSpec{Tools: tools}}
	target := &viewmodel.Conversation{ID: id.String()}
	mounts := 0
	tester := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		display := mounted.dockedDisplay(c, ui.Column(), target, nil)
		if display.Session.RenderTurnResult == nil || target.Session.RenderTurnResult != nil {
			t.Fatal("result slot must be mounted before any card, only in the docked projection")
		}
		display.Session.RenderTurnResult(c, "turn")
	}, 400, 300)
	defer tester.Close()
	defer assertDockedDiagnostics(t, tester)
	tester.Frame()
	seq := "1"
	history := view.ConversationToolHistory{Session: &id, Calls: []view.ConversationToolCall{{Key: "call", Turn: "turn", Sequence: &seq}}}
	mounted.projectResults(history, tools.Present)
	tester.Frame()
	if !tester.HasText("First card") || mounts != 1 {
		t.Fatal("the first card did not appear in the existing result slot")
	}
	history.Calls = nil
	mounted.projectResults(history, nil)
	tester.Frame()
	if tester.HasText("First card") || mounts != 1 {
		t.Fatal("the retired card stayed visible or the surface remounted")
	}
}
