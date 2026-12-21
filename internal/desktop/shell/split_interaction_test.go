package shell

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Use completed conversations and count actual projections, without a feed,
// preview timers or a backend that might deliver unrelated window changes.
func splitInteractionFixture(t *testing.T) (*App, *ui.Tester, map[string]int) {
	t.Helper()
	a, tt := conversationLayoutFixture(t, 1800)
	left := a.Data.Find(a.Sidebar.Selected)
	right := &viewmodel.Conversation{ID: "other", Title: "Other conversation"}
	turn := left.Turns[0]
	for _, cv := range []*viewmodel.Conversation{left, right} {
		cv.Session.Connection = conversation.Connected
		cv.Turns = make([]conversation.Turn, 16)
		for i := range cv.Turns {
			cv.Turns[i] = turn
			cv.Turns[i].ID = fmt.Sprintf("%s-%d", cv.ID, i)
		}
	}
	a.Data.Unassigned = append(a.Data.Unassigned, right)
	projects := make(map[string]int)
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		projects[cv.ID]++
		return &composer.Context{}, &actions{a: a, c: c, cv: cv, comp: comp}
	}
	if !a.panes.Drop(session(left.ID), session(right.ID), panes.Right) {
		t.Fatal("could not split the conversations")
	}
	a.focusPane(session(left.ID))
	a.Notify()
	settle(tt)
	if projects[left.ID] == 0 || projects[right.ID] == 0 {
		t.Fatalf("missing conversation projections: %v", projects)
	}
	return a, tt, projects
}

func TestSplitResizeCommitsOnce(t *testing.T) {
	a, tt, projects := splitInteractionFixture(t)
	a.PanelOpen, a.PanelWidth = true, 400
	a.Notify()
	settle(tt)
	group := a.panes.Displayed()
	if group == nil || len(group.Sizes) != 2 {
		t.Fatal("expected two panes")
	}
	initialShare, nav, details := group.Sizes[0], a.NavWidth, a.PanelWidth
	for _, label := range []string{"", i18n.In("en", "sidebar_toggle"), i18n.In("en", "details")} {
		center := func() ui.Point {
			t.Helper()
			for _, item := range tt.AccessAll() {
				if item.Role == ui.RoleSplitter && item.Name == label && item.Bounds.H > 200 {
					return item.Bounds.Center()
				}
			}
			t.Fatalf("missing splitter %q", label)
			return ui.Point{}
		}
		start := center()
		tt.MoveTo(start)
		tt.PressButton(start, 0, 1)
		tt.Frame()
		before, idle := a.requests.Peek(), projects["other"]
		at := start
		for range 3 {
			at.X += 8
			tt.MoveTo(at)
			tt.Frame()
			if got := center().X; !layoutNear(got, at.X) {
				t.Fatalf("splitter %q lagged during the drag: got %v, want %v", label, got, at.X)
			}
			if a.requests.Peek() != before || projects["other"] != idle {
				t.Fatalf("splitter %q woke the window or idle pane before release", label)
			}
		}
		tt.ReleaseButton(at, 0)
		tt.Frame()
		if got := a.requests.Peek() - before; got != 1 {
			t.Fatalf("splitter %q sent %d window updates, want one on release", label, got)
		}
	}
	p := a.Prefs()
	if len(p.Panes) != 1 || len(p.Panes[0].Sizes) != 2 || p.Panes[0].Sizes[0] != group.Sizes[0] ||
		group.Sizes[0] <= initialShare || p.NavWidth != nav+24 || p.PanelWidth != details-24 {
		t.Fatalf("dragged layout not saved: panes=%v nav=%v details=%v", p.Panes, p.NavWidth, p.PanelWidth)
	}
}

func TestSplitLocalInputAndScroll(t *testing.T) {
	a, tt, projects := splitInteractionFixture(t)
	left := a.Sidebar.Selected
	other := a.Messages.List("other")
	right := a.panes.handle(session("other")).Bounds()
	var input, log ui.Rect
	for _, item := range tt.AccessAll() {
		if item.Bounds.W <= 0 || item.Bounds.X >= right.X {
			continue
		}
		switch item.Role {
		case ui.RoleLog:
			log = item.Bounds
		case ui.RoleTextField:
			if item.Name == i18n.In("en", "composer") {
				input = item.Bounds
			}
		}
	}
	if log.W == 0 || input.W == 0 {
		t.Fatalf("missing left conversation: log=%v input=%v", log, input)
	}
	tt.ClickAt(input.Center())
	settle(tt)
	first, last := other.Visible()
	before, idle := a.requests.Peek(), projects["other"]
	checkIdle := func(action string) {
		t.Helper()
		if a.requests.Peek() != before || projects["other"] != idle {
			t.Fatalf("%s sent %d window updates and %d idle projections", action, a.requests.Peek()-before, projects["other"]-idle)
		}
	}
	for _, point := range []ui.Point{log.Center(), right.Center(), {X: RailWidth + 50, Y: 230}, input.Center()} {
		tt.MoveTo(point)
		tt.Frame()
		checkIdle("hover")
	}
	tt.Type("hello")
	tt.Frame()
	checkIdle("typing")
	if a.Composer(left).Draft != "hello" || a.Composer("other").Draft != "" {
		t.Fatal("typing did not stay in the focused pane")
	}
	if !a.Messages.List(left).AtEnd() {
		t.Fatal("expected the left conversation to start at the bottom")
	}
	tt.Scroll(log.Center(), 0, -600)
	settle(tt)
	if a.Messages.List(left).AtEnd() {
		t.Fatal("the left pane did not scroll")
	}
	if lo, hi := other.Visible(); lo != first || hi != last {
		t.Fatalf("idle pane moved from %d..%d to %d..%d", first, last, lo, hi)
	}
	checkIdle("scrolling")
}
