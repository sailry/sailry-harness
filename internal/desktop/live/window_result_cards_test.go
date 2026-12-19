//go:build !mygo1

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

func TestGeneratedMediaRowsFollowTurnAndPresentationOrder(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}, readOnlyHistory: true}
	history := view.ConversationToolHistory{Session: &m.session}
	for _, item := range []struct{ turn, key, kind string }{
		{"first", "a", "image"}, {"first", "b", "image"},
		{"first", "note", ""}, {"first", "c", "image"},
		{"first", "d", "video"}, {"first", "e", "video"},
		{"first", "f", "other"}, {"first", "g", "other"},
		{"first", "h", "image"}, {"second", "i", "image"},
	} {
		history.Calls = append(history.Calls, view.ConversationToolCall{Turn: item.turn, Key: item.key, Name: item.kind, Sequence: new("1")})
	}
	bounds := make(map[string]ui.Rect)
	m.projectResults(history, func(call view.ConversationToolCall) *view.ActionCard {
		return &view.ActionCard{GeneratedMedia: call.Name, Body: func(c *ui.Context) {
			ui.Box(c).Size(32, 32).Draw(func(_ *ui.Painter, r ui.Rect) { bounds[call.Key] = r })
		}}
	})
	window := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			m.renderResults(c, "first")
			m.renderResults(c, "second")
		})
	}, 640, 500)
	window.Frame()
	var bottom float32
	for _, row := range [][]string{{"a", "b"}, {"note"}, {"c"}, {"d", "e"}, {"f"}, {"g"}, {"h"}, {"i"}} {
		y := bounds[row[0]].Y
		var right float32
		for _, key := range row {
			r := bounds[key]
			if r.H == 0 || r.Y != y || r.Y < bottom || r.X < right {
				t.Fatalf("unexpected layout for %q in row %v: %v", key, row, bounds)
			}
			right = r.X + r.W
		}
		bottom = y + bounds[row[0]].H
	}
}

func TestGeneratedMediaRowKeepsCallIdentityWhileStreaming(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	ids := make(map[string]uint64)
	present := func(call view.ConversationToolCall) *view.ActionCard {
		return &view.ActionCard{GeneratedMedia: "image", Body: func(c *ui.Context) {
			ids[call.Key] = ui.Text(c.Key("stage"), call.State).ID()
		}}
	}
	m.spec.Tools = &view.ConversationToolObserver{PresentRunning: present}
	history := view.ConversationToolHistory{Session: &m.session, Connected: true, Calls: []view.ConversationToolCall{
		{Turn: "t", Key: "a", State: "running"},
	}}
	window := ui.NewTester(func(c *ui.Context) { m.renderResults(c, "t") }, 640, 200)
	refresh := func() {
		clear(ids)
		m.projectResults(history, present)
		window.Frame()
	}
	refresh()
	a := ids["a"]
	history.Calls = append(history.Calls, view.ConversationToolCall{Turn: "t", Key: "b", State: "running"})
	refresh()
	b := ids["b"]
	if a == 0 || a != ids["a"] || b == 0 || b == a {
		t.Fatalf("appending a call changed the first stage or shared its state: %d, %v", a, ids)
	}
	history.Calls[0].State, history.Calls[0].Sequence = "ready", new("1")
	refresh()
	if ids["a"] != a || ids["b"] != b || !window.HasText("ready") || !window.HasText("running") {
		t.Fatalf("completion did not replace the running card in place: %v, %v", ids, window.Texts())
	}
	history.Calls[1].Key = "replacement"
	refresh()
	if ids["a"] != a || ids["replacement"] == b || ids["replacement"] == 0 {
		t.Fatalf("a different call inherited the previous stage: %v", ids)
	}
	history.Calls[0].Key = "new-row"
	refresh()
	if ids["new-row"] == a || ids["new-row"] == 0 {
		t.Fatalf("a different row inherited the previous stage: %v", ids)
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
