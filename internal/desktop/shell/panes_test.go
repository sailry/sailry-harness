package shell

import (
	"cmp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

const themeChat = "sailry-go/theme" // "Port the neutral theme tokens"

// splitThree opens the big conversation with the theme chat on its right
// and a preview terminal below that.
func splitThree(t *testing.T, a *App, tt *ui.Tester) panes.Target {
	t.Helper()
	a.OpenWorkspaceTerminal("split-terminal", "")
	term := a.panes.Active
	if !a.panes.Drop(session(preview.Big), session(themeChat), panes.Right) ||
		!a.panes.Drop(session(themeChat), term, panes.Bottom) {
		t.Fatal("drop")
	}
	a.focusPane(session(themeChat))
	a.Notify()
	tt.Frame()
	tt.Frame()
	return term
}

// buttons counts the buttons named name.
func buttons(tt *ui.Tester, name string) int {
	n := 0
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == name {
			n++
		}
	}
	return n
}

// paneRows are the headers of a split's panes side by side, from left to
// right: each one's buttons by name, those in line with its drag handle from
// the pane before it to its close button.
func paneRows(tt *ui.Tester) []map[string]ui.Rect {
	var handles []ui.Rect
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == i18n.In("en", "pane_drag") && e.Bounds.W > 0 {
			handles = append(handles, e.Bounds)
		}
	}
	slices.SortFunc(handles, func(x, y ui.Rect) int { return cmp.Compare(x.X, y.X) })
	rows := make([]map[string]ui.Rect, len(handles))
	from := float32(0)
	for i, h := range handles {
		// The close button ends the row, one gap after the handle.
		to := h.X + 2*(h.W+4)
		rows[i] = map[string]ui.Rect{}
		for _, e := range tt.AccessAll() {
			if b := e.Bounds; e.Role == ui.RoleButton && b.W > 0 && b.Y == h.Y && b.X >= from && b.X < to {
				rows[i][e.Name] = b
			}
		}
		from = to
	}
	return rows
}

// Find and the overview are one conversation's. Alone, the conversation has
// them in the main card. In a split each conversation's pane
// has its own in its header, before the drag handle and the close button,
// acting on that pane's conversation with its own search bar and overview
// tab; ⌘F is the focused pane's, and a terminal pane has none.
func testPaneActions(t *testing.T) {
	find, overview := i18n.In("en", "chat_search"), i18n.In("en", "chat_assets_title")
	enlarge, drag, shut := i18n.In("en", "shortcut_pane_enlarge"), i18n.In("en", "pane_drag"), i18n.In("en", "close")
	a, tt := newTester(t)
	tt.Resize(1560, 820)
	tt.Frame()
	for _, name := range []string{find, overview} {
		if _, ok := mainHeaderButton(tt, name); !ok || buttons(tt, name) != 1 {
			t.Fatalf("alone: %q in the card %v, %d in the window", name, ok, buttons(tt, name))
		}
	}
	splitTwo(t, a, tt)
	for _, name := range []string{find, overview} {
		if _, ok := headerButton(tt, name); ok || buttons(tt, name) != 2 {
			t.Fatalf("split: %q in the band %v, %d in the window", name, ok, buttons(tt, name))
		}
	}
	if _, shown := status(tt); !shown {
		t.Error("the session status left the band over a split")
	}
	rows := paneRows(tt)
	if len(rows) != 2 {
		t.Fatalf("%d pane headers, want 2", len(rows))
	}
	details := i18n.In("en", "details")
	if _, ok := headerButton(tt, details); !ok || buttons(tt, details) != 1 {
		t.Fatalf("the split has %d details toggles", buttons(tt, details))
	}
	for i, row := range rows {
		f, o, e, d, x := row[find], row[overview], row[enlarge], row[drag], row[shut]
		if f.W != 28 || f.H != 28 || o.W < 28 || o.H != 28 || e.W != 28 || e.H != 28 || o.X != f.X+f.W+4 || e.X != o.X+o.W+4 || d.X != e.X+e.W+4 || x.X != d.X+d.W+4 {
			t.Errorf("pane %d: header actions out of order: Find %v, Overview %v, Enlarge %v, Drag %v, Close %v", i, f, o, e, d, x)
		}
	}
	press := func(r ui.Rect) {
		t.Helper()
		if r.W == 0 {
			t.Fatal("no such button in the pane's header")
		}
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Frame()
		tt.Frame()
	}
	open := func() (big, theme bool) {
		return a.Messages.SearchOpenIn(preview.Big), a.Messages.SearchOpenIn(themeChat)
	}
	// A pane's Find opens its own conversation's bar, whichever pane had the
	// focus, and leaves the other's as it is.
	press(rows[1][find])
	if big, theme := open(); big || !theme {
		t.Fatalf("the second pane's Find: the first's bar open %v, its own %v", big, theme)
	}
	if after := paneRows(tt)[0][find]; after != rows[0][find] {
		t.Errorf("focus moved the first Find button from %v to %v", rows[0][find], after)
	}
	press(paneRows(tt)[0][find])
	if big, theme := open(); !big || !theme {
		t.Fatalf("the first pane's Find: its own bar open %v, the second's %v", big, theme)
	}
	a.Messages.CloseSearchIn(preview.Big)
	a.Notify()
	tt.Frame()
	if big, theme := open(); big || !theme {
		t.Fatalf("closing the first pane's bar: its own open %v, the second's %v", big, theme)
	}
	a.Messages.CloseSearch()
	a.Notify()
	tt.Frame()
	// ⌘F opens the focused pane's bar: the pane whose composer has the focus.
	var inputs []ui.Rect
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleTextField && e.Name == i18n.In("en", "composer") && e.Bounds.W > 0 {
			inputs = append(inputs, e.Bounds)
		}
	}
	slices.SortFunc(inputs, func(x, y ui.Rect) int { return cmp.Compare(x.X, y.X) })
	if len(inputs) != 2 {
		t.Fatalf("%d composers in the split, want 2", len(inputs))
	}
	for i, id := range []string{themeChat, preview.Big} {
		press(inputs[1-i])
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Frame()
		tt.Frame()
		if a.panes.Active != session(id) || !a.Messages.SearchOpenIn(id) || len(a.Messages.SearchSessions()) != 1 {
			t.Fatalf("⌘F in %q: active %v, open %q", id, a.panes.Active, a.Messages.SearchSessions())
		}
		a.Messages.CloseSearch()
		a.Notify()
		tt.Frame()
	}
	// A pane opens its own activity tab in the merged right panel.
	press(paneRows(tt)[1][overview])
	tt.Advance(time.Second)
	tt.Frame()
	if a.Panel.Active.Kind != overviewKind || a.Panel.Active.ID != themeChat || a.activePanelTabOwner() != themeChat {
		t.Fatalf("wrong tab for second pane: %v, active=%v, owner=%q", a.Panel.Active, a.panes.Active, a.activePanelTabOwner())
	}
	if overviewOpen(a, preview.Big) || !overviewOpen(a, themeChat) {
		t.Fatalf("the second pane's overview: the first's open %v, its own %v", overviewOpen(a, preview.Big), overviewOpen(a, themeChat))
	}
	// The first pane selects its own tab without removing the other one.
	press(paneRows(tt)[0][overview])
	if !overviewOpen(a, preview.Big) || overviewOpen(a, themeChat) || len(a.Panel.Tabs) != 2 || a.activePanelTabOwner() != preview.Big {
		t.Fatal("the first pane's overview did not open")
	}
	// Closing a pane returns the conversation actions to the main card
	// and releases the closed pane's inventory.
	press(paneRows(tt)[1][shut])
	tt.Frame()
	if a.panes.Displayed() != nil {
		t.Fatal("the second pane's close did not leave the split")
	}
	for _, name := range []string{find, overview} {
		if _, ok := mainHeaderButton(tt, name); !ok || buttons(tt, name) != 1 {
			t.Errorf("alone again: %q in the card %v, %d in the window", name, ok, buttons(tt, name))
		}
	}
	if _, kept := a.overviews[themeChat]; kept {
		t.Error("the closed pane's overview is kept")
	}
	// A terminal pane has neither: three panes, two conversations.
	a, tt = newTester(t)
	term := splitThree(t, a, tt)
	if buttons(tt, drag) != 3 || buttons(tt, find) != 2 || buttons(tt, overview) != 2 {
		t.Errorf("with a terminal pane: %d handles, %d Find, %d overviews", buttons(tt, drag), buttons(tt, find), buttons(tt, overview))
	}
	// Find with the terminal pane focused is no conversation's.
	a.focusPane(term)
	if id := a.findTarget(); id != "" {
		t.Errorf("Find with the terminal pane focused targets %q", id)
	}
}

// A conversation without a turn has nothing to find or to list: its pane's
// header has neither button, the other pane keeping its own.
func testPaneWithoutTurns(t *testing.T) {
	find, overview := i18n.In("en", "chat_search"), i18n.In("en", "chat_assets_title")
	a, tt := newTester(t)
	a.Sidebar.NewChat()
	empty := a.Sidebar.Selected
	if cv := a.Data.Find(empty); cv == nil || empty == preview.Big || len(cv.Turns) != 0 {
		t.Fatalf("no new chat without turns: %q", empty)
	}
	a.Notify()
	tt.Frame()
	if buttons(tt, find) != 0 || buttons(tt, overview) != 0 {
		t.Error("a conversation without a turn has Find or overview")
	}
	if !a.panes.Drop(session(preview.Big), session(empty), panes.Right) {
		t.Fatal("drop")
	}
	a.Notify()
	tt.Frame()
	tt.Frame()
	rows := paneRows(tt)
	if len(rows) != 2 {
		t.Fatalf("%d pane headers, want 2", len(rows))
	}
	if _, ok := rows[0][find]; !ok {
		t.Error("the first pane's conversation has turns and no Find")
	}
	if _, ok := rows[0][overview]; !ok {
		t.Error("the first pane's conversation has turns and no overview")
	}
	if buttons(tt, find) != 1 || buttons(tt, overview) != 1 {
		t.Errorf("the pane without turns shows actions: %d Find, %d overviews", buttons(tt, find), buttons(tt, overview))
	}
}

func TestPanesRender(t *testing.T) {
	t.Run("live terminal pane", testLiveTerminalPane)
	t.Run("conversation actions per pane", testPaneActions)
	t.Run("pane without turns has no actions", testPaneWithoutTurns)
	// Kit keeps a menu's open state by ID for the window: each composer of
	// a split names its own menus, so one opens alone.
	t.Run("a composer's menu opens in its pane alone", func(t *testing.T) {
		a, tt := newTester(t)
		if !a.panes.Drop(session(preview.Big), session(themeChat), panes.Bottom) {
			t.Fatal("drop")
		}
		a.Notify()
		tt.Frame()
		tt.Frame()
		named := func(name string, roles ...ui.AccessRole) (found []ui.Rect) {
			for _, e := range tt.AccessAll() {
				if e.Name == name && slices.Contains(roles, e.Role) {
					found = append(found, e.Bounds)
				}
			}
			return found
		}
		for _, menu := range []struct{ button, item string }{
			{i18n.In("en", "composer_permission_project"), i18n.In("en", "composer_permission_full")},
		} {
			settle(tt)
			triggers := named(menu.button, ui.RoleMenuButton)
			if len(triggers) != 2 {
				t.Fatalf("%d %q buttons, want one a composer", len(triggers), menu.button)
			}
			b := triggers[0]
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			settle(tt)
			if n := len(named(menu.item, ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio)); n != 1 {
				t.Errorf("one click on %q shows %d %q items, want 1; triggers=%v", menu.button, n, menu.item, triggers)
			}
			tt.Key(0, ui.KeyEscape)
			settle(tt)
		}
	})
	a, tt := newTester(t)
	splitThree(t, a, tt)
	snapshot(t, tt, "panes-split")
	// Each pane has its header: the title, the drag handle and close.
	for _, title := range []string{"Virtualized transcript stress test", "Port the neutral theme tokens", "Terminal"} {
		if !tt.HasText(title) {
			t.Errorf("no pane titled %q: %q", title, tt.Texts())
		}
	}
	if n := buttons(tt, "Drag to split"); n != 3 {
		t.Errorf("%d drag handles", n)
	}
	// The band names the page; the terminal is a marked preview.
	if !tt.HasText("Projects") || !tt.HasText("Terminal UI preview with project and worktree ownership; no PTY or shell is started") {
		t.Errorf("header or terminal preview: %q", tt.Texts())
	}
	// The focused pane is the sidebar's selection.
	if a.Sidebar.Selected != themeChat {
		t.Errorf("selected %q", a.Sidebar.Selected)
	}
	// Another session chosen in the sidebar stands alone, the split
	// coming back with one of its panes.
	clickSidebarRow(t, tt, "Outline for the trip report")
	if a.panes.Displayed() != nil || tt.HasText("Drag to split") {
		t.Fatal("the split still shows")
	}
	clickSidebarRow(t, tt, "Port the neutral theme tokens")
	if a.panes.Displayed() == nil {
		t.Fatal("the split does not come back")
	}
}

// The pointer on shown panes: a click focuses one, a drag on the divider
// resizes two. Each case on its own App.
func TestPanePointer(t *testing.T) {
	t.Run("FocusFollowsClick", func(t *testing.T) {
		a, tt := newTester(t)
		splitThree(t, a, tt)
		// The first pane's drag handle, at its header's right.
		r, ok := tt.AccessByRole(ui.RoleButton, "Drag to split")
		if !ok {
			t.Fatal("no header")
		}
		// A click in the pane's body, under its header.
		tt.ClickAt(ui.Point{X: r.Bounds.X - 200, Y: r.Bounds.Y + 200})
		tt.Frame()
		if a.panes.Active != session(preview.Big) || a.Sidebar.Selected != preview.Big {
			t.Fatalf("active %v, selected %q", a.panes.Active, a.Sidebar.Selected)
		}
	})
	t.Run("Resize", func(t *testing.T) {
		a, tt := newTester(t)
		splitThree(t, a, tt)
		g := a.panes.Displayed()
		before := g.Sizes[0]
		var handle ui.AccessInfo
		for _, e := range tt.AccessAll() {
			// Exclude the named sidebar and details resize handles.
			if e.Role == ui.RoleSplitter && e.Name == "" && e.Bounds.H > handle.Bounds.H {
				handle = e
			}
		}
		if handle.Bounds.H == 0 || !layoutNear(handle.Bounds.W, cardGap) {
			t.Fatalf("unexpected gap between the side-by-side cards: %v", handle.Bounds)
		}
		stacked := false
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleSplitter && e.Bounds.W > e.Bounds.H {
				stacked = stacked || layoutNear(e.Bounds.H, cardGap)
			}
		}
		if !stacked {
			t.Fatal("missing resize gutter between the stacked cards")
		}
		x, y := handle.Bounds.X+handle.Bounds.W/2, handle.Bounds.Y+handle.Bounds.H/2
		tt.MoveTo(ui.Point{X: x, Y: y})
		tt.Frame()
		snapshot(t, tt, "panes-handle-hover")
		tt.PressButton(ui.Point{X: x, Y: y}, 0, 1)
		for i := 1; i <= 10; i++ {
			tt.MoveTo(ui.Point{X: x + float32(i)*10, Y: y})
			tt.Frame()
		}
		tt.ReleaseButton(ui.Point{X: x + 100, Y: y}, 0)
		tt.Frame()
		if g.Sizes[0] <= before || g.Sizes[0]+g.Sizes[1] < 0.999 || g.Sizes[0]+g.Sizes[1] > 1.001 {
			t.Fatalf("sizes %v from %v", g.Sizes, before)
		}
	})
}

func TestPaneClose(t *testing.T) {
	a, tt := newTester(t)
	term := splitThree(t, a, tt)
	stopped := 0
	a.Panel.TerminalActions = &panel.TerminalActions{Close: func(string) { stopped++ }}
	closeButtons := func() []ui.AccessInfo {
		var out []ui.AccessInfo
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleButton && e.Name == "Close" {
				out = append(out, e)
			}
		}
		return out
	}
	// The panes' close buttons in visual order: big, theme, terminal.
	list := closeButtons()
	if len(list) < 3 {
		t.Fatalf("%d close buttons", len(list))
	}
	last := list[len(list)-1].Bounds
	tt.ClickAt(ui.Point{X: last.X + last.W/2, Y: last.Y + last.H/2})
	tt.Frame()
	snapshot(t, tt, "panes-close-terminal")
	if a.panes.Group(term) >= 0 || a.HasWorkspaceTerminal(term.ID) || stopped != 0 || tt.HasText("Close terminal") {
		t.Fatalf("closing the surface: groups %v, terminal %v, stopped %d", a.panes.Groups, a.HasWorkspaceTerminal(term.ID), stopped)
	}
	// A session leaves the split at once; one pane left stands alone.
	list = closeButtons()
	first := list[0].Bounds
	tt.ClickAt(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2})
	tt.Frame()
	if len(a.panes.Groups) != 0 || tt.HasText("Drag to split") {
		t.Fatalf("groups %d", len(a.panes.Groups))
	}
	if a.Sidebar.Selected != themeChat {
		t.Fatalf("selected %q", a.Sidebar.Selected)
	}
	// ⌘W in the first of two panes closes it while the panes build; the tree the
	// build walks keeps both children, so it does not index past one, and the
	// focus goes to the other pane.
	t.Run("EarlierPaneByKey", func(t *testing.T) {
		a, tt := newTester(t)
		r := splitTwo(t, a, tt)
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + 200})
		tt.Frame()
		if a.panes.Active != session(preview.Big) {
			t.Fatalf("active %v", a.panes.Active)
		}
		tt.Key(ui.Cmd, ui.KeyW)
		tt.Frame()
		if len(a.panes.Groups) != 0 || a.panes.Active != session(themeChat) || a.Sidebar.Selected != themeChat {
			t.Fatalf("groups %v, active %v, selected %q", a.panes.Groups, a.panes.Active, a.Sidebar.Selected)
		}
	})
}

// dragTo drags from the centre of the element named from to (x, y) in
// steps, a frame each, calling during before letting go.
func dragTo(t *testing.T, tt *ui.Tester, from ui.AccessInfo, x, y float32, during func()) {
	t.Helper()
	sx, sy := from.Bounds.X+from.Bounds.W/2, from.Bounds.Y+from.Bounds.H/2
	tt.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	for i := 1; i <= 12; i++ {
		f := float32(i) / 12
		tt.MoveTo(ui.Point{X: sx + (x-sx)*f, Y: sy + (y-sy)*f})
		tt.Frame()
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if during != nil {
		during()
	}
	tt.ReleaseButton(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	tt.Frame()
}

// TestPaneDrags groups the cases of one behavior; each keeps its own fixture.
// Over 1 s: every pointer step of each drag is a full frame of the App, and
// the five drop zones each split a fresh App with the largest conversation.
func TestPaneDrags(t *testing.T) {
	t.Run("DragSessionSplits", testDragSessionSplits)
	t.Run("DragProjectTerminal", testDragProjectTerminal)
	t.Run("DragTerminalTab", testDragTerminalTab)
	t.Run("DragPaneIntoEarlierPane", testDragPaneIntoEarlierPane)
}

func testDragSessionSplits(t *testing.T) {
	a, tt := newFastTester(t)
	row := visibleSidebarRow(t, tt, "Port the neutral theme tokens")
	// Onto the right of the conversation shown alone.
	dragTo(t, tt, row, 1150, 400, func() {
		snapshot(t, tt, "panes-drag-right")
	})
	g := a.panes.Displayed()
	if g == nil || g.Axis != panes.Row || !slices.Equal(g.Targets(), []panes.Target{session(preview.Big), session(themeChat)}) {
		t.Fatalf("split: %+v", a.panes.Groups)
	}
	if a.Sidebar.Selected != themeChat {
		t.Fatalf("focus %q", a.Sidebar.Selected)
	}
	// Then another below the first pane, by its left half's lower part.
	row = visibleSidebarRow(t, tt, "Outline for the trip report")
	dragTo(t, tt, row, 520, 700, nil)
	if got := len(a.panes.Displayed().Targets()); got != 3 || a.panes.Displayed().Children[0].Axis != panes.Column {
		t.Fatalf("%d panes: %+v", got, a.panes.Displayed().Children[0])
	}
	// A pane's header handle moves it: the dinner pane to the centre of
	// the theme pane trades their places.
	var handles []ui.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == "Drag to split" {
			handles = append(handles, e)
		}
	}
	if len(handles) != 3 {
		t.Fatalf("%d handles", len(handles))
	}
	dinner := a.panes.Displayed().Targets()[1]
	var from ui.AccessInfo
	for _, h := range handles {
		if h.Bounds.Y > 400 {
			from = h
		}
	}
	dragTo(t, tt, from, 1000, 450, nil)
	if got := a.panes.Displayed().Targets(); got[2] != dinner || got[1] != session(themeChat) {
		t.Fatalf("swap: %v", got)
	}
}

func testDragProjectTerminal(t *testing.T) {
	for _, fixture := range []struct {
		name      string
		pane      panes.Kind
		open      bool
		wantOpens int
	}{
		{"reported", panes.Terminal, false, 1},
		{"already open", panes.Terminal, true, 0},
		{"no workspace pane", "", false, 0},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			a, tt := newFastTester(t)
			project := a.Data.ProjectOf(preview.Big)
			term := ProjectTerminal{ID: "reported-pty", Title: "Project shell", Updated: preview.Now}
			opens := 0
			a.Sidebar.Actions = &sidebar.Actions{
				TerminalPane: fixture.pane,
				Terminals: func(p *preview.Project) []ProjectTerminal {
					if p == project {
						return []ProjectTerminal{term}
					}
					return nil
				},
				OpenTerminal: func(id string) {
					opens++
					a.OpenWorkspaceTerminal(id, term.Title)
					a.KeepWorkspaceTerminal(id)
				},
			}
			if fixture.open {
				a.OpenWorkspaceTerminal(term.ID, term.Title)
				a.KeepWorkspaceTerminal(term.ID)
				a.focusPane(session(preview.Big))
			}
			a.Notify()
			tt.Frame()
			row := visibleSidebarRow(t, tt, term.Title)
			dragTo(t, tt, row, 1150, 400, func() {
				if opens != 0 || a.HasWorkspaceTerminal(term.ID) != fixture.open || a.panes.Active != session(preview.Big) {
					t.Fatalf("drag-over changed the workspace: opens %d, active %v", opens, a.panes.Active)
				}
			})
			target := panes.Target{Kind: panes.Terminal, ID: term.ID}
			g := a.panes.Displayed()
			if fixture.pane == "" {
				if opens != 0 || g != nil {
					t.Fatalf("dragging a row without pane support: opens %d, group %v", opens, g)
				}
				click(t, tt, term.Title)
				tt.Frame()
				if opens != 1 {
					t.Fatalf("clicking the row opened it %d times", opens)
				}
				return
			}
			if opens != fixture.wantOpens || g == nil || g.Axis != panes.Row || !slices.Equal(g.Targets(), []panes.Target{session(preview.Big), target}) || a.panes.Active != target {
				t.Fatalf("drop: opens %d, active %v, groups %v", opens, a.panes.Active, a.panes.Groups)
			}
		})
	}
}

func testDragTerminalTab(t *testing.T) {
	a, tt := newTester(t)
	a.PanelOpen = true
	a.Panel.New(panel.Terminal)
	a.Notify()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	tab, ok := tt.AccessByRole(ui.RoleButton, "Terminal")
	if !ok {
		t.Fatalf("no terminal tab: %q", tt.Texts())
	}
	// A sidebar terminal stays in its right-panel tab when dragged.
	dragTo(t, tt, tab, 500, 700, func() {
		snapshot(t, tt, "panes-drag-terminal")
	})
	terminal := panes.Target{Kind: panes.Terminal, ID: a.Panel.Active.ID}
	if a.panes.Displayed() != nil || a.HasWorkspaceTerminal(terminal.ID) {
		t.Fatalf("sidebar terminal joined the workspace: %+v", a.panes.Groups)
	}
	if a.Sidebar.Selected != preview.Big || !slices.Contains(a.Panel.Tabs, panel.Tab{Kind: panel.Terminal, ID: terminal.ID}) {
		t.Fatalf("selected %q, tabs %v", a.Sidebar.Selected, a.Panel.Tabs)
	}
}

func TestPanesPersist(t *testing.T) {
	a, tt := newTester(t)
	term := splitThree(t, a, tt)
	a.panes.Displayed().Sizes[0], a.panes.Displayed().Sizes[1] = 0.3, 0.7
	dir := t.TempDir()
	if err := SavePrefs(dir, a.Prefs()); err != nil {
		t.Fatal(err)
	}
	b := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	b.SetPrefs(LoadPrefs(dir))
	tb := uitest.New(b.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(tb.Close)
	tb.Frame()
	// The selected session's group comes back with its shares.
	g := b.panes.Displayed()
	if g == nil || !slices.Equal(g.Targets(), []panes.Target{session(preview.Big), session(themeChat), term}) || g.Sizes[0] != 0.3 {
		t.Fatalf("restored: %+v", b.panes.Groups)
	}
	// A terminal whose independent surface is gone leaves its group.
	p := LoadPrefs(dir)
	p.WorkspaceTerminals = nil
	c := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	c.SetPrefs(p)
	if got := c.panes.Members(session(themeChat)); len(got) != 2 {
		t.Fatalf("pruned: %v", got)
	}
	// A session that is not there yet, as a remote host's before it
	// connects, keeps its pane for when it is: the layout is saved whole
	// meanwhile and comes back with the session.
	full := preview.Load()
	var later *preview.Conversation
	for _, pr := range full.Projects {
		for i, cv := range pr.Conversations {
			if cv.ID == themeChat {
				later, pr.Conversations = cv, slices.Delete(slices.Clone(pr.Conversations), i, i+1)
			}
		}
	}
	if later == nil {
		t.Fatal("no theme chat in the preview")
	}
	d := NewWithAssembly(full, TestHarnessAssembly())
	d.SetPrefs(LoadPrefs(dir))
	td := uitest.New(d.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(td.Close)
	td.Frame()
	if got := d.panes.Members(session(preview.Big)); len(got) != 2 || slices.Contains(got, session(themeChat)) {
		t.Fatalf("panes without the absent session: %v", got)
	}
	if saved := d.Prefs().Panes; len(saved) != 1 || !slices.Equal(saved[0].Targets(), []panes.Target{session(preview.Big), session(themeChat), term}) {
		t.Fatalf("saved without the absent session's pane: %+v", saved)
	}
	pr := full.ProjectOf(preview.Big)
	pr.Conversations = append(pr.Conversations, later)
	d.Notify()
	td.Frame()
	if g := d.panes.Displayed(); g == nil || !slices.Equal(g.Targets(), []panes.Target{session(preview.Big), session(themeChat), term}) || g.Sizes[0] != 0.3 {
		t.Fatalf("the session's pane did not come back: %+v", d.panes.Groups)
	}
	// A layout the user changed meanwhile is the one kept.
	pr.Conversations = pr.Conversations[:len(pr.Conversations)-1]
	d.Notify()
	td.Frame()
	if !d.panes.Detach(term) {
		t.Fatal("detach")
	}
	td.Frame()
	pr.Conversations = append(pr.Conversations, later)
	d.Notify()
	td.Frame()
	if len(d.panes.Groups) != 0 || len(d.Prefs().Panes) != 0 {
		t.Fatalf("a changed layout was replaced: %+v", d.panes.Groups)
	}
}

func TestTerminalSplitKeys(t *testing.T) {
	a, tt := newTester(t)
	tt.Resize(1440, 820)
	tt.Frame()
	term := splitThree(t, a, tt)
	// A click in the terminal pane's body gives it the focus.
	r, ok := tt.Find("Terminal UI preview with project and worktree ownership; no PTY or shell is started")
	if !ok {
		t.Fatal("no terminal pane")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y - 60})
	tt.Frame()
	if a.panes.Active != term {
		t.Fatalf("active %v", a.panes.Active)
	}
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if n := len(a.panes.Displayed().Targets()); n != 4 || a.panes.Active.Kind != panes.Terminal || a.panes.Active == term {
		t.Fatalf("⌘D: %d panes, active %v", n, a.panes.Active)
	}
	right := a.panes.Active
	tt.Frame()
	tt.KeyRepeat(ui.Cmd, ui.KeyD)
	if got := len(a.panes.Displayed().Targets()); got != 4 || a.panes.Active != right {
		t.Fatalf("repeated Cmd+D: %d panes, active %v", got, a.panes.Active)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	tt.Frame()
	if n := len(a.panes.Displayed().Targets()); n != 5 {
		t.Fatalf("⌘⇧D: %d panes", n)
	}
	if got := a.panes.Members(right); got[len(got)-1] != a.panes.Active {
		t.Fatalf("below: %v", got)
	}
	snapshot(t, tt, "panes-terminal-keys")
}

// splitTwo shows the big conversation and the theme chat side by side,
// returning the bounds of the first pane under its header: as wide as
// the second, which runs from the split handle to the window's edge.
func splitTwo(t *testing.T, a *App, tt *ui.Tester) ui.Rect {
	t.Helper()
	if !a.panes.Drop(session(preview.Big), session(themeChat), panes.Right) {
		t.Fatal("drop")
	}
	a.Notify()
	tt.Frame()
	tt.Frame()
	var handle, split ui.AccessInfo
	for _, e := range tt.AccessAll() {
		switch {
		case e.Role == ui.RoleButton && e.Name == "Drag to split":
			handle = e
		case e.Role == ui.RoleSplitter && e.Name == "" && e.Bounds.H > split.Bounds.H:
			split = e
		}
	}
	if handle.Name == "" || split.Bounds.H == 0 {
		t.Fatal("no split")
	}
	top := handle.Bounds.Y + handle.Bounds.H
	left := a.panes.handle(session(preview.Big)).Bounds()
	if !layoutNear(left.X+left.W, split.Bounds.X) {
		t.Fatalf("first pane %v is not beside the split handle %v", left, split.Bounds)
	}
	return ui.Rect{X: left.X, Y: top, W: left.W, H: split.Bounds.Y + split.Bounds.H - top}
}

// Splitting A | B and dragging B's header into A, at its centre or any
// edge: the drop applies while the panes build, and the tree the build
// walks stays as it was, so B is neither built twice nor indexed past.
func testDragPaneIntoEarlierPane(t *testing.T) {
	big, theme := session(preview.Big), session(themeChat)
	for _, c := range []struct {
		name   string
		fx, fy float32
		want   func(*panes.Node) bool
	}{
		{"centre", 0.5, 0.5, func(g *panes.Node) bool {
			return g.Axis == panes.Row && slices.Equal(g.Targets(), []panes.Target{theme, big})
		}},
		{"left", 0.1, 0.5, func(g *panes.Node) bool {
			return g.Axis == panes.Row && slices.Equal(g.Targets(), []panes.Target{theme, big})
		}},
		{"right", 0.9, 0.5, func(g *panes.Node) bool {
			return g.Axis == panes.Row && slices.Equal(g.Targets(), []panes.Target{big, theme})
		}},
		{"top", 0.5, 0.1, func(g *panes.Node) bool {
			return g.Axis == panes.Column && slices.Equal(g.Targets(), []panes.Target{theme, big})
		}},
		{"bottom", 0.5, 0.9, func(g *panes.Node) bool {
			return g.Axis == panes.Column && slices.Equal(g.Targets(), []panes.Target{big, theme})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, tt := newTester(t)
			r := splitTwo(t, a, tt)
			var from ui.AccessInfo
			for _, e := range tt.AccessAll() {
				if e.Role == ui.RoleButton && e.Name == "Drag to split" && e.Bounds.X > r.X+r.W {
					from = e
				}
			}
			dragTo(t, tt, from, r.X+r.W*c.fx, r.Y+r.H*c.fy, nil)
			if g := a.panes.Displayed(); g == nil || !c.want(g) {
				t.Fatalf("groups %+v", a.panes.Groups[0].Targets())
			}
			tt.Frame()
		})
	}
}

// A terminal shown alone is the page and has no pane header; in a split it
// has one like the other panes.
func TestLoneTerminalHasNoPaneHeader(t *testing.T) {
	a, tt := newTester(t)
	a.OpenWorkspaceTerminal("lone-terminal", "")
	a.Notify()
	tt.Frame()
	tt.Frame()
	drag := i18n.In("en", "pane_drag")
	if a.panes.Active.Kind != panes.Terminal || a.panes.Displayed() != nil || buttons(tt, drag) != 0 {
		t.Fatalf("a lone terminal shows a pane header: %q", tt.Texts())
	}
	term := a.panes.Active
	if !a.panes.Drop(term, session(preview.Big), panes.Right) {
		t.Fatal("drop")
	}
	a.Notify()
	tt.Frame()
	tt.Frame()
	if buttons(tt, drag) != 2 {
		t.Fatalf("split panes lost their headers: %d", buttons(tt, drag))
	}
}
