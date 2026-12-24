package shell

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Each mounted conversation keeps a controller across feed deliveries. Text
// advances its generation without invalidating the resource catalog.
type splitFeedActions struct {
	*actions
	generation  uint64
	projections int
}

func (f *splitFeedActions) TranscriptGeneration() uint64       { return f.generation }
func (f *splitFeedActions) TranscriptResourceRevision() uint64 { return 1 }

func splitInteractionFixture(t *testing.T) (*App, *ui.Tester, map[string]*splitFeedActions) {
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
	feeds := make(map[string]*splitFeedActions)
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		feed := feeds[cv.ID]
		if feed == nil {
			feed = &splitFeedActions{actions: &actions{a: a, c: c, cv: cv, comp: comp}, generation: 1}
			feeds[cv.ID] = feed
		}
		feed.projections++
		a.TrackSession(cv.Node, cv.ID, cv)
		return &composer.Context{}, feed
	}
	if !a.panes.Drop(session(left.ID), session(right.ID), panes.Right) {
		t.Fatal("could not split the conversations")
	}
	a.focusPane(session(left.ID))
	a.Notify()
	settle(tt)
	if feeds[left.ID] == nil || feeds[right.ID] == nil {
		t.Fatalf("missing conversation projections: %v", feeds)
	}
	return a, tt, feeds
}

func TestSplitResizeCommitsOnce(t *testing.T) {
	a, tt, feeds := splitInteractionFixture(t)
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
		before, idle := a.requests.Peek(), feeds["other"].projections
		at := start
		for range 3 {
			at.X += 8
			tt.MoveTo(at)
			tt.Frame()
			if got := center().X; !layoutNear(got, at.X) {
				t.Fatalf("splitter %q lagged during the drag: got %v, want %v", label, got, at.X)
			}
			if a.requests.Peek() != before || feeds["other"].projections != idle {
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
	a, tt, feeds := splitInteractionFixture(t)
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
	before, idle := a.requests.Peek(), feeds["other"].projections
	checkIdle := func(action string) {
		t.Helper()
		if a.requests.Peek() != before || feeds["other"].projections != idle {
			t.Fatalf("%s sent %d window updates and %d idle projections", action, a.requests.Peek()-before, feeds["other"].projections-idle)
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

func TestSplitStreamKeepsSiblingState(t *testing.T) {
	for _, state := range []string{"Selection", "Loading"} {
		t.Run(state, func(t *testing.T) {
			a, tt, feeds := splitInteractionFixture(t)
			left, right := a.Data.Find(a.Sidebar.Selected), a.Data.Find("other")
			const selected = "Keep this selection"
			loader := i18n.In("en", "chat_history_loading")
			right.Turns = []conversation.Turn{{ID: "selected", User: selected, Reply: conversation.Reply{
				Status: conversation.Completed, Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: "Understood"}},
			}}}
			right.Session.Loading = state == "Loading"
			feeds[right.ID].generation++
			a.NotifySession(right.ID)

			// Deliver new snapshots through the shell watch, not directly to the list.
			previous := left.Status
			left.Status = viewmodel.Running
			left.Turns = append(slices.Clone(left.Turns), conversation.Turn{ID: "stream", User: "Start streaming"})
			deliver := func(text string, done bool) {
				t.Helper()
				turns := slices.Clone(left.Turns)
				reply := conversation.Reply{Status: conversation.Running, Phase: conversation.Generating,
					Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: text}}}
				if done {
					left.Status = previous
					reply.Status, reply.Phase = conversation.Completed, conversation.PhaseNone
				}
				turns[len(turns)-1].Reply = reply
				left.Turns = turns
				feeds[left.ID].generation++
				a.NotifySession(left.ID)
				tt.Frame()
				if !tt.HasText("Start streaming") {
					t.Fatalf("missing active row: %q", tt.Texts())
				}
			}
			deliver("Streaming", false)
			settle(tt)
			rightPane := *a.panes.handle(session(right.ID))
			if !right.Session.Loading {
				r, ok := tt.Find(selected)
				if !ok || r.W == 0 || r.X < rightPane.Bounds().X {
					t.Fatalf("missing text in the right pane: %v", r)
				}
				end := ui.Point{X: r.X + r.W - 1, Y: r.Center().Y}
				tt.Press(ui.Point{X: r.X + 1, Y: r.Center().Y}, 0)
				tt.MoveTo(r.Center())
				tt.MoveTo(end)
				tt.Frame()
				tt.Release(end)
				tt.Frame()
				tt.Frame()
			}
			checkSibling := func() {
				t.Helper()
				if !rightPane.Valid() || *a.panes.handle(session(right.ID)) != rightPane {
					t.Fatal("stream remounted the right pane")
				}
				if state == "Loading" {
					if !tt.HasText(loader) || tt.HasText(selected) {
						t.Fatal("sibling loader disappeared or exposed stale history")
					}
					return
				}
				quote, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_quote"))
				if !ok || quote.Bounds.X < rightPane.Bounds().X || tt.HasText(loader) {
					t.Fatal("the right pane lost its selection or flashed a loader")
				}
			}
			checkSibling()
			before, idle := a.requests.Peek(), feeds[right.ID].projections
			const final = "Streaming one two three done"
			for _, text := range []string{"Streaming one", "Streaming one two", "Streaming one two three", final} {
				deliver(text, text == final)
				// Check the first frame too: a remounted loader may return after its delay.
				checkSibling()
				tt.Advance(150 * time.Millisecond)
				checkSibling()
				tt.Advance(time.Second)
				if !tt.HasText(text) {
					t.Fatalf("missing streamed reply %q: %q", text, tt.Texts())
				}
			}
			if a.requests.Peek() != before || feeds[right.ID].projections != idle {
				t.Fatal("stream woke the whole window or projected its sibling")
			}
			if state == "Loading" {
				right.Session.Loading = false
				feeds[right.ID].generation++
				a.NotifySession(right.ID)
				settle(tt)
				if tt.HasText(loader) || !tt.HasText(selected) {
					t.Fatal("right pane did not reveal history on its own delivery")
				}
				return
			}
			quote, _ := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_quote"))
			var copied bool
			for _, b := range tt.AccessAll() {
				if b.Role == ui.RoleButton && b.Name == i18n.In("en", "message_copy") && layoutNear(b.Bounds.Center().Y, quote.Bounds.Center().Y) && b.Bounds.X >= rightPane.Bounds().X {
					tt.ClickAt(b.Bounds.Center())
					copied = true
					break
				}
			}
			if !copied {
				t.Fatal("missing copy in right selection toolbar")
			}
			tt.Frame()
			if got := tt.Clipboard(); !strings.Contains(got, "this") || !strings.Contains(selected, got) {
				t.Fatalf("sibling selection copied %q", got)
			}
		})
	}
}

func TestSplitEnlargeRetainsStreamingNeighbor(t *testing.T) {
	a, tt, feeds := splitInteractionFixture(t)
	defer checkShellSignals(t, tt)
	left, right := session(a.Sidebar.Selected), session("other")
	cv := a.Data.Find(right.ID)
	cv.Status = viewmodel.Running
	cv.Turns = slices.Clone(cv.Turns)
	cv.Turns[len(cv.Turns)-1].Reply = conversation.Reply{Status: conversation.Running, Phase: conversation.Generating,
		Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: "Streaming beside the active pane"}}}
	feed := feeds[right.ID]
	feed.generation++
	a.NotifySession(right.ID)
	settle(tt)
	active, neighbor := *a.panes.handle(left), *a.panes.handle(right)
	leftRect, rightRect := active.Bounds(), neighbor.Bounds()
	if !neighbor.Valid() || !tt.HasText("Streaming beside the active pane") {
		t.Fatal("missing streaming pane")
	}
	for i := range 6 {
		turns := slices.Clone(cv.Turns)
		answer := fmt.Sprintf("Streaming beside the active pane %d", i)
		turns[len(turns)-1].Reply.Blocks = []conversation.Block{{Kind: conversation.TextBlock, Text: answer}}
		cv.Turns = turns
		feed.generation++
		a.NotifySession(right.ID)
		var button ui.Rect
		if i%2 == 0 {
			rows := paneRows(tt)
			if len(rows) != 2 {
				t.Fatalf("step %d found %d pane headers", i, len(rows))
			}
			button = rows[0][i18n.In("en", "shortcut_pane_enlarge")]
		} else if restore, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "pane_restore")); ok {
			button = restore.Bounds
		}
		if button.W <= 0 {
			t.Fatalf("missing size button at step %d", i)
		}
		tt.ClickAt(button.Center())
		tt.Frame()
		if (a.panes.enlarged == left) != (i%2 == 0) {
			t.Fatalf("wrong pane at step %d: %v", i, a.panes.enlarged)
		}
		if !neighbor.Valid() || neighbor != *a.panes.handle(right) {
			t.Fatalf("step %d replaced the streaming neighbor", i)
		}
		tt.Advance(120 * time.Millisecond)
		if !active.Valid() || active != *a.panes.handle(left) {
			t.Fatalf("step %d replaced the enlarged conversation", i)
		}
		if i%2 == 0 {
			got := active.Bounds()
			if !layoutNear(got.X, leftRect.X) || !layoutNear(got.X+got.W, rightRect.X+rightRect.W) || tt.HasText(answer) {
				t.Fatalf("enlarged pane did not take the entire split: %v, original panes %v and %v", got, leftRect, rightRect)
			}
		} else if active.Bounds() != leftRect || neighbor.Bounds() != rightRect || !tt.HasText(answer) {
			t.Fatalf("step %d did not restore the original layout with the latest reply", i)
		}
		if len(a.sessions) != 2 {
			t.Fatalf("stale or duplicated feed at step %d: %d sessions", i, len(a.sessions))
		}
	}
}

func TestSplitZoomPreservesReadingAndDraft(t *testing.T) {
	a, tt, _ := splitInteractionFixture(t)
	defer checkShellSignals(t, tt)
	left, right := session(a.Sidebar.Selected), session("other")
	var field, log ui.Rect
	for _, item := range tt.AccessAll() {
		if item.Bounds.X < a.panes.handle(right).Bounds().X {
			continue
		}
		if item.Role == ui.RoleTextField && item.Name == i18n.In("en", "composer") {
			field = item.Bounds
		}
		if item.Role == ui.RoleLog {
			log = item.Bounds
		}
	}
	if field.W <= 0 || log.W <= 0 {
		t.Fatal("missing right pane controls")
	}
	tt.ClickAt(field.Center())
	tt.Type("keep pending text")
	settle(tt)
	tt.Scroll(log.Center(), 0, -800)
	settle(tt)
	list := a.Messages.List(right.ID)
	first, last := list.Visible()
	if list.AtEnd() || a.Composer(right.ID).Draft != "keep pending text" {
		t.Fatal("could not prepare inactive pane")
	}
	rows := paneRows(tt)
	tt.ClickAt(rows[0][i18n.In("en", "shortcut_pane_enlarge")].Center())
	settle(tt)
	if a.panes.enlarged != left || a.panes.Active != left || !a.panes.handle(left).FocusWithin() {
		t.Fatal("inactive pane did not take focus")
	}
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleSplitter && item.Name == "" {
			t.Fatal("splitter still accessible")
		}
	}
	tt.Type("active text")
	settle(tt)
	if a.Composer(left.ID).Draft != "active text" {
		t.Fatal("typing did not go to the enlarged conversation")
	}
	restore, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "pane_restore"))
	if !ok {
		t.Fatal("no restore button")
	}
	tt.ClickAt(restore.Bounds.Center())
	settle(tt)
	if a.Composer(right.ID).Draft != "keep pending text" || a.Composer(left.ID).Draft != "active text" {
		t.Fatal("lost draft")
	}
	if lo, hi := list.Visible(); lo != first || hi != last || list != a.Messages.List(right.ID) {
		t.Fatalf("reading position changed from %d..%d to %d..%d", first, last, lo, hi)
	}
}

func TestSplitZoomNested(t *testing.T) {
	a, tt, _ := splitInteractionFixture(t)
	defer checkShellSignals(t, tt)
	left, right, lower := session(a.Sidebar.Selected), session("other"), session("lower")
	cv := *a.Data.Find(right.ID)
	cv.ID = lower.ID
	cv.Title = "Lower pane"
	a.Data.Unassigned = append(a.Data.Unassigned, &cv)
	if !a.panes.Drop(right, lower, panes.Bottom) {
		t.Fatal("nested split failed")
	}
	a.focusPane(lower)
	a.Notify()
	settle(tt)
	tree := a.panes.Displayed()
	before := map[panes.Target]ui.Rect{}
	for _, target := range []panes.Target{left, right, lower} {
		before[target] = a.panes.handle(target).Bounds()
	}
	a.toggleEnlarged(a.context, lower)
	settle(tt)
	if got := a.panes.handle(lower).Bounds(); !layoutNear(got.X, before[left].X) || !layoutNear(got.W, a.mainPane.Bounds().W) || !layoutNear(got.H, before[left].H) || !layoutNear(got.Y, before[left].Y) {
		t.Fatalf("nested zoom got %v in %v", got, a.mainPane.Bounds())
	}
	a.toggleEnlarged(a.context, lower)
	settle(tt)
	for target, old := range before {
		if got := a.panes.handle(target).Bounds(); got != old || tree != a.panes.Displayed() {
			t.Fatalf("restoring %v: got %v want %v", target, got, old)
		}
	}
}

func TestSplitEditsRetainSurvivingConversations(t *testing.T) {
	a, tt, _ := splitInteractionFixture(t)
	defer checkShellSignals(t, tt)
	left, right, lower := session(a.Sidebar.Selected), session("other"), session("lower")
	cv := *a.Data.Find(right.ID)
	cv.ID = lower.ID
	cv.Title = "Lower pane"
	a.Data.Unassigned = append(a.Data.Unassigned, &cv)
	var field ui.Rect
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleTextField && item.Name == i18n.In("en", "composer") && item.Bounds.X < a.panes.handle(right).Bounds().X {
			field = item.Bounds
			break
		}
	}
	if field.W <= 0 {
		t.Fatal("no composer")
	}
	tt.ClickAt(field.Center())
	tt.Type("keep this draft")
	settle(tt)
	original := *a.panes.handle(left)
	check := func(action string, targets ...panes.Target) {
		t.Helper()
		a.Notify()
		tt.Frame()
		if !original.Valid() || original != *a.panes.handle(left) {
			t.Fatalf("%s replaced the surviving pane", action)
		}
		for _, target := range targets {
			if r := a.panes.handle(target).Bounds(); r.W < 100 || r.H < 100 {
				t.Fatalf("%s empty first frame %v: %v", action, target, r)
			}
		}
		settle(tt)
		if len(a.sessions) != len(targets) || a.Composer(left.ID).Draft != "keep this draft" {
			t.Fatalf("%s lost draft or retained extra feeds: %d", action, len(a.sessions))
		}
	}
	for range 3 {
		a.closePane(a.context, right)
		check("close to one", left)
		a.dropPane(a.context, left, right, "", panes.Right)
		check("create", left, right)
		neighbor := *a.panes.handle(right)
		a.dropPane(a.context, right, lower, "", panes.Bottom)
		check("nest", left, right, lower)
		a.closePane(a.context, lower)
		check("collapse", left, right)
		if !neighbor.Valid() || neighbor != *a.panes.handle(right) {
			t.Fatal("nested edit replaced its neighbor")
		}
	}
}
