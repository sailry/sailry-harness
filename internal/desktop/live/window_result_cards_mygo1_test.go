//go:build mygo1

package live

import (
	"testing"

	s "github.com/egoist/mygo/style"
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
	turn := ui.NewSignal("first")
	window := ui.NewTester(func() { c := ui.Current(); ui.DynamicOn(turn.Get, func(turn string) { m.renderResults(c, turn) }) }, 400, 500)
	defer window.Close()
	window.Frame()
	for _, label := range []string{"Storyboard", "Two scenes", "16:9", "Ready", "Cover"} {
		if !window.HasText(label) {
			t.Fatalf("missing %q in result", label)
		}
	}
	cover, ok := window.AccessByRole(ui.RoleButton, "Cover")
	if !ok || cover.Disabled {
		t.Fatal("missing media button")
	}
	window.ClickAt(ui.Point{X: cover.Bounds.X + cover.Bounds.W/2, Y: cover.Bounds.Y + cover.Bounds.H/2})
	window.Frame()
	if !opened {
		t.Fatal("media action not delivered")
	}
	turn.Set("later")
	window.Frame()
	if window.HasText("Storyboard") {
		t.Fatal("result crossed a turn")
	}
	m.session = protocol.SessionID{2}
	turn.Set("first")
	window.Frame()
	if window.HasText("Storyboard") {
		t.Fatal("result crossed a session")
	}
}

func TestResultBodyTracksPresentationWithoutReplayingTheTool(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{3}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{{Turn: "owner", Key: "work", Sequence: new("1")}}}
	presentations, state := 0, ui.NewSignal("Pending")
	m.projectResults(history, func(view.ConversationToolCall) *view.ActionCard {
		presentations++
		return &view.ActionCard{Body: func(c *ui.Context) { ui.Text(state) }}
	})
	window := ui.NewTester(func() { c := ui.Current(); m.renderResults(c, "owner") }, 300, 200)
	defer window.Close()
	window.Frame()
	if !window.HasText("Pending") {
		t.Fatal("initial state is missing")
	}
	state.Set("Accepted")
	window.Frame()
	if !window.HasText("Accepted") || window.HasText("Pending") || presentations != 1 {
		t.Fatal("update required another tool result")
	}
}

func TestMountedResultRefreshesPresentationAtSameSequence(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{
		{Turn: "t", Key: "card", State: "returned", Sequence: new("4")},
		{Turn: "t", Key: "custom", State: "returned", Sequence: new("5")},
	}}
	window := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() { m.renderResults(ui.Current(), "t") })
	}, 480, 400)
	defer window.Close()
	var clicked string
	refresh := func(label, action string, disabled bool) {
		m.projectResults(history, func(call view.ConversationToolCall) *view.ActionCard {
			if call.Key == "custom" {
				return &view.ActionCard{Body: func(*ui.Context) { ui.Text("Body " + label) }}
			}
			return &view.ActionCard{Title: label, Detail: "Detail " + label, Buttons: []view.CardButton{
				{Label: "Select", Disabled: disabled, Run: func() { clicked = action }},
			}}
		})
		window.Frame()
	}
	refresh("Before", "first", true)
	if b, ok := window.AccessByRole(ui.RoleButton, "Select"); !ok || !b.Disabled || !window.HasText("Body Before") {
		t.Fatal("initial projection is missing")
	}
	refresh("After", "second", false)
	for _, prefix := range []string{"", "Detail ", "Body "} {
		if !window.HasText(prefix+"After") || window.HasText(prefix+"Before") {
			t.Fatalf("stale projection: %v", window.Texts())
		}
	}
	// The code and visible fields are identical; only the captured action changed.
	refresh("After", "third", false)
	button, ok := window.AccessByRole(ui.RoleButton, "Select")
	if !ok || button.Disabled {
		t.Fatal("updated action is not enabled")
	}
	window.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	window.Frame()
	if clicked != "third" {
		t.Fatalf("invoked stale action %q", clicked)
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
			ui.Box().Style(s.Size(32, 32)).Draw(func(_ *ui.Painter, r ui.Rect) { bounds[call.Key] = r })
		}}
	})
	window := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			m.renderResults(c, "first")
			m.renderResults(c, "second")
		})
	}, 640, 500)
	defer window.Close()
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
			ui.Text(call.State).Key("stage")
		}}
	}
	m.spec.Tools = &view.ConversationToolObserver{PresentRunning: present}
	history := view.ConversationToolHistory{Session: &m.session, Connected: true, Calls: []view.ConversationToolCall{
		{Turn: "t", Key: "a", State: "running"},
	}}
	stages := make(map[string]ui.Element)
	mounted := make(map[string]int)
	window := ui.NewTester(func() {
		m.resultSlots("t", func(slot ui.Element, result mountedResult) {
			stages[result.key] = slot
			mounted[result.key]++
			result.card.Render(ui.Current())
		})
	}, 640, 200)
	defer window.Close()
	refresh := func() {
		m.projectResults(history, present)
		window.Frame()
		clear(ids)
		for key, el := range stages {
			if el.Valid() {
				ids[key] = el.ID()
			}
		}
	}
	refresh()
	a := ids["a"]
	history.Calls = append(history.Calls, view.ConversationToolCall{Turn: "t", Key: "b", State: "running"})
	refresh()
	b := ids["b"]
	if a == 0 || a != ids["a"] || b == 0 || b == a || mounted["a"] != 1 {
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
	history.Calls = nil
	refresh()
	if len(ids) != 0 || window.HasText("ready") || window.HasText("running") {
		t.Fatalf("cleared results retained mounted stages: %v", ids)
	}
}

func TestGeneratedMediaRefreshesOnlyChangedCallAtSameSequence(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{
		{Turn: "t", Key: "a", Sequence: new("1"), Result: []byte(`"old"`)},
		{Turn: "t", Key: "b", Sequence: new("2"), Result: []byte(`"player"`)},
	}}
	mounts := make(map[string]int)
	window := ui.NewTester(func() { m.renderResults(ui.Current(), "t") }, 600, 300)
	defer window.Close()
	refresh := func() {
		m.projectResults(history, func(call view.ConversationToolCall) *view.ActionCard {
			return &view.ActionCard{GeneratedMedia: "video", Body: func(*ui.Context) {
				mounts[call.Key]++
				ui.Text(string(call.Result))
			}}
		})
		window.Frame()
	}
	refresh()
	history.Calls[0].Result = []byte(`"new"`)
	refresh()
	if !window.HasText(`"new"`) || window.HasText(`"old"`) || mounts["a"] != 2 || mounts["b"] != 1 {
		t.Fatalf("media refresh was not local: %v, %v", mounts, window.Texts())
	}
}

func TestMountedApprovalRejectsRetiredActionsBeforeAndAfterQueue(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{2}
	r := pluginWindowFixture(t, &pluginViewTestNode{snapshot: snapshot})
	m := &windowDockedConversation{runtime: r, session: protocol.SessionID{1}}
	checks := 0
	m.spec.CanSend = func() bool {
		checks++
		return false
	}
	queued := func() int {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.queue)
	}
	var confirm, cancel func()
	m.spec.Tools = &view.ConversationToolObserver{PresentApproval: func(call view.ConversationToolCall, yes, no func()) *view.ActionCard {
		confirm, cancel = yes, no
		return &view.ActionCard{Buttons: []view.CardButton{{Label: "Confirm", Run: yes}, {Label: "Cancel", Run: no}}}
	}}
	call := view.ConversationToolCall{Turn: "one", Key: "tool", Approval: "approval"}
	history := view.ConversationToolHistory{Session: &m.session, Connected: true, Calls: []view.ConversationToolCall{call}}
	m.projectResults(history, nil)
	window := ui.NewTester(func() { m.renderResults(ui.Current(), "one") }, 400, 200)
	defer window.Close()
	window.Frame()
	click := func(label string) {
		t.Helper()
		b, ok := window.AccessByRole(ui.RoleButton, label)
		if !ok || b.Disabled {
			t.Fatalf("missing %s action", label)
		}
		window.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
		window.Frame()
		if n := queued(); n != 1 {
			t.Fatalf("%s queued %d decisions", label, n)
		}
	}
	oldConfirm, oldCancel := confirm, cancel
	click("Confirm")
	history.Calls[0].Approval = "replacement"
	m.projectResults(history, nil)
	pluginViewRunQueue(r)
	oldConfirm()
	oldCancel()
	if checks != 0 || queued() != 0 {
		t.Fatal("retired actions reached the send gate or were enqueued on the same session")
	}
	window.Frame()
	click("Cancel")
	oldConfirm, oldCancel = confirm, cancel
	history.Calls = nil
	m.projectResults(history, nil)
	history.Calls = []view.ConversationToolCall{{Turn: "one", Key: "tool", Approval: "replacement"}}
	m.projectResults(history, nil)
	pluginViewRunQueue(r)
	oldConfirm()
	oldCancel()
	if checks != 0 || queued() != 0 {
		t.Fatal("reappearing approval revived a retired binding")
	}
	window.Frame()
	click("Confirm")
	pluginViewRunQueue(r)
	m.projectResults(history, nil)
	window.Frame()
	click("Cancel")
	pluginViewRunQueue(r)
	if checks != 2 {
		t.Fatalf("expected both live buttons to reach the send gate, got %d checks", checks)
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
	window := ui.NewTester(func() { c := ui.Current(); m.renderResults(c, "one") }, 300, 200)
	defer window.Close()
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
