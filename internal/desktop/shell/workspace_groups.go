//go:build !mygo1

package shell

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type workspaceGroupReveal struct {
	shown any // the shown tab's key
	width float32
}

// workspaceGroupWidth is the tabs' width in the room the strip leaves, each
// tab as wide as its title up to groupTabMax. More remain reachable
// by horizontal scrolling rather than covering page actions. A lone unkept
// entry uses the page title only when it is already shown.
func (a *App) workspaceGroupWidth(c *ui.Context, room float32) float32 {
	tabs := a.headerTabs(c)
	if len(tabs) == 0 || len(tabs) == 1 && tabs[0].shown && !tabs[0].kept {
		return 0
	}
	width := float32(len(tabs)-1) * (2*kit.StripGap + 1)
	for _, t := range tabs {
		w, _ := c.MeasureText(0, ui.Span{Text: t.title, Size: kit.RowFont})
		width += min(w+tabChrome, groupTabMax)
	}
	return min(width, max(room, 0))
}

// workspaceGroups are the band's tabs in the strip tabs' look, a short
// divider between each two. A group's has the split mark and
// its panes' titles; one standing alone its title and a close button, a
// terminal's in italics while it only passes. Each has its system menu:
// close, a terminal's also keep or stop keeping, or undo the split. Each
// uses MyGo's button input, so presses do not drag the title bar.
func (a *App) workspaceGroups(c *ui.Context, width float32) {
	w := &a.panes
	a.rememberGroupFocus(w.Active)
	for member := range w.groupFocus {
		if w.Group(member) < 0 {
			delete(w.groupFocus, member)
		}
	}
	p := theme.Of(c)
	tabs := a.headerTabs(c)
	strip := ui.ScrollHorizontal(c.Key("workspace-groups")).Width(width).Height(HeaderHeight).Shrink(0).
		Scrollbars(false).Gap(kit.StripGap).AlignItems(ui.Center)
	var shown any
	for _, t := range tabs {
		if t.shown {
			shown = t.key()
		}
	}
	last := ui.Local(strip, "revealed", func() workspaceGroupReveal { return workspaceGroupReveal{} })
	reveal := last.shown != shown || last.width != width
	// The first build has no layout to reveal. Keep the request for the next
	// frame; after that, ordinary scrolling can leave the shown tab behind.
	if strip.LayoutBounds().W > 0 {
		*last = workspaceGroupReveal{shown: shown, width: width}
	}
	strip.Children(func() {
		for i, t := range tabs {
			if i > 0 {
				kit.StripDivider(c, "divider-"+strconv.Itoa(i))
			}
			// Shown in the strip tabs' fill, but revealed only when it
			// changes: StripTab's active tab would scroll back every frame.
			// A tab is cut to the strip, so one that alone outgrows it keeps
			// its close button in view.
			b, hovered := kit.StripTab(c, t.key(), t.title, false, min(groupTabMax, width))
			if t.shown {
				b.Background(p.TabActive).TextColor(p.TabActiveText).AccessSelected(true)
				if reveal {
					b.ScrollIntoView()
				}
			}
			b.Shrink(0)
			a.tabReorder(c, b, t, tabs)
			if t.group != nil {
				a.groupTab(c, b, t, hovered)
				continue
			}
			a.aloneTab(c, b, t, tabs, hovered)
		}
	})
}

// tabReorder makes a header tab drag into another place in the strip, as
// More's rows do: dimmed in place while the copy follows the pointer, it
// goes before the tab it is dropped on, or after it past its middle, an
// insertion line marking that edge while it is over the tab.
func (a *App) tabReorder(c *ui.Context, b ui.Element, t headerTab, tabs []headerTab) {
	b.Drag(panes.Drag{Target: t.alone, TabKey: t.key()})
	if b.Dragging() {
		b.Opacity(0.5)
	}
	x, _, in := b.PointerPosition()
	after := x >= b.Bounds().W/2
	if v, ok := ui.Drop[panes.Drag](b); ok && in && v.TabKey != nil {
		a.moveTab(tabs, v.TabKey, t, after)
	}
	if v, ok := ui.DragOver[panes.Drag](b); ok && in && v.TabKey != nil && v.TabKey != t.key() {
		primary := theme.Of(c).Primary
		b.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			at := r.X
			if after {
				at = r.X + r.W - 2
			}
			pt.Fill(ui.Rect{X: at, Y: r.Y + 4, W: 2, H: r.H - 8}, primary, 1)
		})
	}
}

// groupTab is a split group's tab: it shows the group, and its menu undoes
// the split.
func (a *App) groupTab(c *ui.Context, b ui.Element, t headerTab, hovered bool) {
	label := i18n.T(c, "pane_group", "number", strconv.Itoa(t.index+1))
	kit.StripTabBody(c, b, icons.Columns, t.title, t.shown, hovered, false, "", nil).Label(label)
	kit.Tooltip(c, b, label+": "+t.title)
	group := t.group
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T(c, "workspace_tab_unsplit")).Chosen() {
			a.panes.Dissolve(a.panes.Group(group.Targets()[0]))
		}
	})
	b.OnClick(func() { a.openHeaderTab(c, t) })
}

// aloneTab is the tab of a session or terminal standing alone. A session's
// is open until closed; a terminal's is kept, or passing in italics until a
// double click keeps it. Closing it closes the tab, never the session's task
// or the terminal, and, while it shows, shows its neighbour.
func (a *App) aloneTab(c *ui.Context, b ui.Element, t headerTab, tabs []headerTab, hovered bool) {
	resource := a.workspacePane(t.alone.Kind)
	if resource != nil && !t.kept {
		b.Italic()
	}
	close := func() { a.closeHeaderTab(c, t, tabs) }
	var icon *ui.SVG
	var status func()
	if resource != nil {
		icon = resource.Icon
	} else if cv := a.paneSession(t.alone); cv != nil {
		status = func() { sidebar.StatusMark(c, cv.Status) }
	}
	kit.StripTabBodyWith(c, b, icon, status, t.title, hovered, i18n.T(c, "close"), close)
	kit.Tooltip(c, b, t.title)
	if resource != nil && b.DoubleClicked() {
		a.panes.Keep(t.alone)
	}
	b.ContextMenu(func(m *ui.Menu) {
		if resource != nil {
			keep := "workspace_tab_keep"
			if t.kept {
				keep = "workspace_tab_release"
			}
			if m.Item(i18n.T(c, keep)).Chosen() {
				if t.kept {
					a.panes.Release(t.alone)
				} else {
					a.panes.Keep(t.alone)
				}
			}
			m.Separator()
		}
		if m.Item(i18n.T(c, "close")).Chosen() {
			close()
		}
	})
	b.OnClick(func() { a.openHeaderTab(c, t) })
}

// Closing a neighboring tab can reveal a result without opening it.
func (a *App) openHeaderTab(c *ui.Context, t headerTab) {
	a.showTab(c, t)
	a.Sidebar.Acknowledge(a.paneSession(a.panes.Active))
}

// showTab shows what a tab names: a group's last focused pane, or the
// session or terminal standing alone.
func (a *App) showTab(c *ui.Context, t headerTab) {
	target := t.alone
	if t.group != nil {
		target = a.workspaceGroupTarget(t.group)
	}
	a.Page = ConversationPage
	a.focusPane(target)
	// A session standing alone shows in the main column, whose focus
	// takes ⌘W; a split's pane and a terminal have their own.
	if t.group == nil && target.Kind == panes.Session {
		a.mainPane.Focus(c)
		return
	}
	a.panes.handle(target).Focus(c)
}

// closeShownTab is ⌘W on a session standing alone: its tab closes as its
// close button does and the next tab shows. Only the window's tab goes; the
// session runs on.
func (a *App) closeShownTab(c *ui.Context) {
	tabs := a.headerTabs(c)
	for _, t := range tabs {
		if t.shown && t.group == nil {
			a.closeHeaderTab(c, t, tabs)
			return
		}
	}
}
