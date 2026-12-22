package shell

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func workspaceGroupWidth(c *ui.Context, tabs []headerTab, room float32) float32 {
	if len(tabs) == 0 || len(tabs) == 1 && tabs[0].shown && !tabs[0].kept {
		return 0
	}
	width := float32(len(tabs)-1) * (2*kit.StripGap + 1)
	for _, t := range tabs {
		w := c.ShapeText(t.title, s.FontSize(kit.RowFont), 0).Width
		width += min(w+tabChrome, groupTabMax)
	}
	return min(width, max(room, 0))
}

// Keep the horizontal scroll owner while tabs change. The selected tab is
// revealed on selection or width changes only; manual scrolling is retained.
func (a *App) workspaceGroups(c *ui.Context, tabs func() []headerTab, width func() float32) {
	w := &a.panes
	a.rememberGroupFocus(w.Active)
	for member := range w.groupFocus {
		if w.Group(member) < 0 {
			delete(w.groupFocus, member)
		}
	}
	if w.strip == nil {
		w.strip = ui.NewScrollState()
	}
	first := ui.NewMemo(func() any {
		if list := tabs(); len(list) > 0 {
			return list[0].key()
		}
		return nil
	})
	ui.Watch(func() bool {
		return slices.ContainsFunc(tabs(), func(t headerTab) bool { return t.shown })
	}, func(shown, _ bool) {
		if !shown {
			w.revealed = nil
		}
	})
	strip := ui.Row().Key("workspace-groups").TrackScroll(w.strip).Scrollbars(false).Style(s.Overflow(s.ScrollX), s.Width(width), s.Height(HeaderHeight), s.Shrink(0), s.Gap(kit.StripGap), s.Align(s.Center))
	strip.Children(func() {
		ui.For(tabs, headerTab.key, func(t headerTab) {
			ui.Show(func() bool { return first.Get() != t.key() }, func() { kit.StripDivider(c, "divider") })
			ui.Dynamic(func() {
				b, hovered := kit.WorkspaceTab(c, t.key(), t.title, t.shown, groupTabMax)
				b.Style(s.MaxWidth(func() float32 { return min(groupTabMax, width()) }))
				if t.shown {
					ui.Watch(width, func(v, _ float32) {
						if w.revealed != t.key() || w.stripWidth != v {
							b.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
						w.revealed, w.stripWidth = t.key(), v
					})
				}
				a.tabReorder(c, b, t, tabs)
				if t.group != nil {
					a.groupTab(c, b, t, hovered)
				} else {
					a.aloneTab(c, b, t, tabs, hovered)
				}
			})
		})
	})
}

func (a *App) tabReorder(c *ui.Context, b ui.Element, t headerTab, tabs func() []headerTab) {
	dragging := ui.NewSignal(false)
	b.Drag(panes.Drag{Target: t.alone, TabKey: t.key()}).OnDragging(dragging.Set).Style(s.When(dragging, s.Opacity(.5)))
	valid := func(v panes.Drag) bool { return v.TabKey != nil && v.TabKey != t.key() }
	after := func(at ui.Point) bool {
		r := b.Bounds()
		return at.X >= r.X+r.W/2
	}
	var over, right bool
	b.OnDrop(func(v panes.Drag, at ui.Point) {
		if valid(v) {
			a.moveTab(tabs(), v.TabKey, t, after(at))
			a.Notify()
		}
	}).OnDragOver(func(v panes.Drag, in bool) {
		over = in && valid(v)
		b.Repaint()
	}).OnDragMove(func(v panes.Drag, at ui.Point) {
		right = after(at)
		b.Repaint()
	}).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if !over {
			return
		}
		if right {
			r.X += r.W - 2
		}
		pt.Fill(ui.Rect{X: r.X, Y: r.Y + 4, W: 2, H: r.H - 8}, theme.Of(c).Primary, 1)
	})
}

func (a *App) groupTab(c *ui.Context, b ui.Element, t headerTab, hovered ui.Reader[bool]) {
	label := i18n.T(c, "pane_group", "number", strconv.Itoa(t.index+1))
	kit.StripTabBody(c, b, icons.Columns, t.title, t.shown, hovered, false, "", nil).Label(label)
	kit.Tooltip(c, b, label+": "+t.title)
	b.ContextMenu(func(m *ui.Menu) {
		m.Item(i18n.T(c, "workspace_tab_unsplit")).OnClick(a.action(func() {
			a.panes.Dissolve(a.panes.Group(t.group.Targets()[0]))
		}))
	})
	b.OnClick(a.action(func() { a.openHeaderTab(c, t) }))
}

func (a *App) aloneTab(c *ui.Context, b ui.Element, t headerTab, tabs func() []headerTab, hovered ui.Reader[bool]) {
	resource := a.workspacePane(t.alone.Kind)
	close := a.action(func() { a.closeHeaderTab(c, t, tabs()) })
	var icon *ui.SVG
	var status func()
	if resource != nil {
		icon = resource.Icon
		if !t.kept {
			b.Style(s.Italic(true)).OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
					a.panes.Keep(t.alone)
					a.Notify()
				}
			})
		}
	} else if a.paneSession(t.alone) != nil {
		status = func() {
			type mark struct {
				status  viewmodel.Status
				visible bool
			}
			current := ui.NewMemo(func() mark {
				a.Observe()
				if cv := a.paneSession(t.alone); cv != nil {
					return mark{cv.Status, true}
				}
				return mark{}
			})
			ui.Dynamic(func() {
				if m := current.Get(); m.visible {
					sidebar.StatusMark(c, m.status)
				}
			})
		}
	}
	kit.StripTabBodyWith(c, b, icon, status, t.title, hovered, i18n.T(c, "close"), close)
	kit.Tooltip(c, b, t.title)
	b.ContextMenu(func(m *ui.Menu) {
		if resource != nil {
			keep := "workspace_tab_keep"
			if t.kept {
				keep = "workspace_tab_release"
			}
			m.Item(i18n.T(c, keep)).OnClick(a.action(func() {
				if t.kept {
					a.panes.Release(t.alone)
				} else {
					a.panes.Keep(t.alone)
				}
			}))
			m.Separator()
		}
		m.Item(i18n.T(c, "close")).OnClick(close)
	})
	b.OnClick(a.action(func() { a.openHeaderTab(c, t) }))
}

func (a *App) openHeaderTab(c *ui.Context, t headerTab) {
	a.showTab(c, t)
	a.Sidebar.Acknowledge(a.paneSession(a.panes.Active))
}

func (a *App) showTab(c *ui.Context, t headerTab) {
	target := t.alone
	if t.group != nil {
		target = a.workspaceGroupTarget(t.group)
	}
	a.Page = ConversationPage
	a.focusPane(target)
	a.requestPaneFocus(target)
}

// closeShownTab is ⌘W on a session standing alone: its tab closes as its
// close button does and the next tab shows. Only the window's tab goes; the
// session runs on.
func (a *App) closeShownTab(c *ui.Context) {
	tabs := a.headerTabs(c)
	for _, t := range tabs {
		if t.shown && t.group == nil {
			// Closing the last tab changes the route's Close binding, not
			// the displayed conversation. Keep its keyboard scope alive.
			if len(tabs) == 1 && a.mainPane.FocusWithin() {
				a.panes.pendingFocus = t.alone
			}
			a.closeHeaderTab(c, t, tabs)
			return
		}
	}
}
