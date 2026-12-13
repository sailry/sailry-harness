package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMountedResultBlocksStayWithCompletedTurn(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{
		{Turn: "later", Key: "pending"}, {Turn: "first", Key: "completed", Sequence: new("2")},
	}}
	opened := false
	m.projectResults(history, func(call view.ConversationToolCall) *view.ActionCard {
		if call.Key != "completed" {
			t.Fatal("pending result presented")
		}
		return &view.ActionCard{Title: "Storyboard", Detail: "Two scenes", Chips: view.ChipStrip{"16:9", "Ready"}, Media: view.MediaGrid{{Title: "Cover", Open: func() { opened = true }}}}
	})
	turn := "first"
	window := ui.NewTester(func(c *ui.Context) { m.renderResults(c, turn) }, 400, 500)
	window.Frame()
	for _, label := range []string{"Storyboard", "Two scenes", "16:9", "Ready", "Cover"} {
		if !window.HasText(label) {
			t.Fatalf("missing %q in result", label)
		}
	}
	click(t, window, ui.RoleButton, "Cover")
	if !opened {
		t.Fatal("media action not delivered")
	}
	turn = "later"
	window.Frame()
	if window.HasText("Storyboard") {
		t.Fatal("result crossed a turn")
	}
	turn = "first"
	m.session = protocol.SessionID{2}
	window.Frame()
	if window.HasText("Storyboard") {
		t.Fatal("result crossed a session")
	}
}

func TestResultBodyTracksPresentationWithoutReplayingTheTool(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{3}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{{Turn: "owner", Key: "work", Sequence: new("1")}}}
	presentations, state := 0, "Pending"
	m.projectResults(history, func(view.ConversationToolCall) *view.ActionCard {
		presentations++
		return &view.ActionCard{Body: func(c *ui.Context) { ui.Text(c, state) }}
	})
	window := ui.NewTester(func(c *ui.Context) { m.renderResults(c, "owner") }, 300, 200)
	window.Frame()
	if !window.HasText("Pending") {
		t.Fatal("initial state is missing")
	}
	state = "Accepted"
	window.Frame()
	if !window.HasText("Accepted") || window.HasText("Pending") || presentations != 1 {
		t.Fatal("update required another tool result")
	}
}

func TestOnlyCurrentWritableMountPresentsPendingApprovals(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	var confirm, cancel func()
	m.spec.Tools = &view.ConversationToolObserver{PresentApproval: func(call view.ConversationToolCall, yes, no func()) *view.ActionCard {
		if call.Key != "approved-tool" {
			t.Fatalf("unrelated call: %+v", call)
		}
		confirm, cancel = yes, no
		return &view.ActionCard{Title: "Review the proposal"}
	}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{
		{Turn: "one", Key: "running-tool"}, {Turn: "one", Key: "approved-tool", Approval: "pending-receipt"},
	}}
	m.projectResults(history, nil)
	if confirm == nil || cancel == nil || len(m.results["one"]) != 1 {
		t.Fatal("missing pending proposal")
	}
	m.readOnlyHistory = true
	confirm()
	window := ui.NewTester(func(c *ui.Context) { m.renderResults(c, "one") }, 300, 200)
	window.Frame()
	if window.HasText("Review the proposal") {
		t.Fatal("a withdrawn approval remained actionable in history before refresh")
	}
	m.projectResults(history, nil)
	if len(m.results) != 0 {
		t.Fatal("read-only history retained a pending action")
	}
	m.readOnlyHistory, m.closed = false, true
	cancel()
}

func TestRunningCardIsReplacedByResult(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	m.spec.Tools = &view.ConversationToolObserver{PresentRunning: func(call view.ConversationToolCall) *view.ActionCard {
		return &view.ActionCard{Title: "Generating"}
	}}
	history := view.ConversationToolHistory{Session: &m.session, Connected: true, Calls: []view.ConversationToolCall{{Turn: "t", Key: "c", State: "running"}}}
	project := func(want string) {
		t.Helper()
		m.projectResults(history, func(view.ConversationToolCall) *view.ActionCard { return &view.ActionCard{Title: "Ready"} })
		got := m.results["t"]
		if want == "" && len(got) == 0 {
			return
		}
		if len(got) != 1 || got[0].key != "c" || got[0].card.Title != want {
			t.Fatalf("expected %q, got %+v", want, got)
		}
	}
	project("Generating")
	m.readOnlyHistory = true
	project("")
	m.readOnlyHistory = false
	history.Connected = false
	project("")
	history.Connected = true
	call := &history.Calls[0]
	call.Approval = "pending"
	project("")
	call.Approval = ""
	for _, call.State = range []string{"waiting", "interrupted", "cancelled"} {
		project("")
	}
	call.State = "returned"
	call.Sequence = new("42")
	project("Ready")
}
