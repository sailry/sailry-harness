package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// A tab or drop can select a pane before its element exists. The pending
// request belongs only to that target and is consumed as its view mounts.
func (a *App) requestPaneFocus(t panes.Target) {
	w := &a.panes
	w.pendingFocus = t
	if a.standsAlone() {
		a.mainPane.Focus()
	} else if h := w.focus[t]; h != nil {
		h.Focus()
	}
}

// A permanent horizontal viewport lets a split cross the minimum-width
// threshold without replacing any transcript, editor or terminal.
func (a *App) split(c *ui.Context) bool {
	g := a.panes.Displayed()
	a.Messages.Split = g != nil
	if g == nil {
		if t := a.panes.Active; t.Kind != panes.Session && a.paneExists(t) {
			a.paneView(c, t, false)
			return true
		}
		return false
	}
	viewport := ui.Row().Key("split-overflow").Style(s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch))
	size := viewport.Size()
	zoom := a.splitZoom
	scroll := ui.NewScrollState()
	viewport.TrackScroll(scroll)
	var offset float32
	ui.Watch(zoom.Get, func(next, previous panes.Target) {
		if next == (panes.Target{}) {
			if previous != (panes.Target{}) {
				scroll.ScrollTo(offset, 0)
			}
		} else if previous == (panes.Target{}) {
			offset = ui.Untrack(scroll.X)
		}
	})
	gap := ui.NewMemo(func() float32 { return cardGap / c.Zoom() })
	viewport.Children(func() {
		// The scroll axis is unbounded, so flex-grow alone would leave
		// the content at its minimum even in a wide window.
		ui.Column().Key("split-content").Style(s.Shrink(0), s.Align(s.Stretch), s.Width(func() float32 {
			if zoom.Get() != (panes.Target{}) {
				return size.Get().Width
			}
			return max(size.Get().Width, paneMinWidth(g, gap.Get()))
		})).Children(func() { a.paneNode(c, g, gap.Get) })
	})
	return true
}

func (a *App) paneNode(c *ui.Context, n *panes.Node, gap func() float32) {
	if n.Leaf() {
		t := n.Target
		ui.DynamicOn(func() paneSource { return a.paneSource(t) }, func(paneSource) { a.paneView(c, t, true) })
		return
	}
	keys := make([]any, len(n.Children))
	// Follow the selected leaf through both horizontal and vertical splits.
	branches := make(map[panes.Target]int)
	for i, ch := range n.Children {
		targets := ch.Targets()
		keys[i] = targets[0]
		for _, t := range targets {
			branches[t] = i
		}
	}
	zoom := a.splitZoom
	only := ui.NewMemo(func() int {
		if i, ok := branches[zoom.Get()]; ok {
			return i
		}
		return -1
	})
	minimums := func() []float32 {
		g := gap()
		widths := make([]float32, len(n.Children))
		for i, ch := range n.Children {
			widths[i] = paneMinWidth(ch, g)
		}
		return widths
	}
	kit.DockSplitFunc(c, n.Axis == panes.Column, gap, n.Sizes, minimums, keys, only.Get, func(i int) {
		a.paneNode(c, n.Children[i], gap)
	}, a.Notify)
}

// A saved split target only names the session ID. Switching to its twin
// on another host replaces that leaf, leaving the other panes mounted.
type paneSource struct {
	target    panes.Target
	node      string
	available bool
}

func (a *App) paneSource(t panes.Target) paneSource {
	a.Observe()
	source := paneSource{target: t}
	if cv := a.paneSession(t); cv != nil {
		source.node, source.available = cv.Node, true
	}
	return source
}

func (a *App) paneView(c *ui.Context, t panes.Target, header bool) {
	w := &a.panes
	col := ui.Column().Key(t).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch))
	if header {
		col = a.contentCard(c, col)
	}
	a.pane(c, col, w.handle(t), nil, func() { a.closePane(c, t) })
	if w.pendingFocus == t && w.Active == t {
		w.pendingFocus = panes.Target{}
		col.Focus()
	}
	pane := a.workspacePane(t.Kind)
	if t.Kind == panes.Session {
		a.paneKeys(c, col, t)
	} else if pane != nil && pane.Split != nil {
		for _, key := range []struct {
			mods ui.Modifiers
			side panes.Placement
		}{{ui.Cmd, panes.Right}, {ui.Cmd | ui.Shift, panes.Bottom}} {
			kit.OnShortcutOnce(col, key.mods, ui.KeyD, func() {
				side := key.side
				if len(w.Members(t)) >= panes.Limit || !a.canSplitPane(c, t, side) {
					return
				}
				if id, ok := pane.Split(a, t.ID); ok {
					a.dropPane(c, t, panes.Target{Kind: t.Kind, ID: id}, "", side)
					a.Notify()
				}
			})
		}
	}
	// Follow keyboard focus changes only; a model notification while the
	// previous pane still owns focus must not undo a sidebar selection.
	ui.Watch(col.FocusWithin, func(inside, was bool) {
		if inside && w.Active != t && w.Group(t) >= 0 {
			a.focusPane(t)
			a.Sidebar.Acknowledge(a.paneSession(t))
			a.Notify()
		} else if inside != was && pane != nil && pane.Split != nil {
			a.Notify()
		}
	})
	a.dockPane(c, col, t, func() {
		if header {
			a.paneHeader(c, t)
		}
		if pane != nil {
			if pane.Exists(a, t.ID) {
				pane.Render(a, c, t.ID)
			}
		} else if cv := a.paneSession(t); cv != nil {
			a.conversation(c, cv, col)
		}
	})
}

func (a *App) paneHeader(c *ui.Context, t panes.Target) {
	pane := a.workspacePane(t.Kind)
	title := func() string { a.Observe(); return a.paneTitle(c, t) }
	ui.Row().Key("pane-header").Style(s.Height(mainHeaderHeight), s.Shrink(0), s.PaddingX(14), s.Gap(4), s.Align(s.Center), s.Overflow(s.ClipX)).Children(func() {
		if pane != nil && pane.HeaderTitle != nil {
			ui.Row().Key("identity").Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.ClipX)).Children(func() { pane.HeaderTitle(a, c, t.ID) })
		} else {
			ui.Text(title).Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.TextColor(func() s.Color {
				a.Observe()
				if a.panes.Active == t {
					return theme.Of(c).Foreground
				}
				return theme.Of(c).MutedForeground
			}))
		}
		if t.Kind == panes.Session {
			a.conversationActions(c, a.paneSession(t), 28)
		} else if pane != nil && pane.HeaderActions != nil {
			pane.HeaderActions(a, c, t.ID, 28)
		}
		zoom := a.splitZoom
		ui.DynamicOn(func() bool { return zoom != nil && zoom.Get() == t }, func(enlarged bool) {
			a.paneSizeButton(c, t, enlarged)
		})
		ui.Dynamic(func() {
			label := i18n.T(c, "pane_drag")
			drag := kit.GhostLook(c, ui.ButtonBase().Key("pane-drag").Label(label), false).Style(s.Size(28), s.Cursor(s.CursorGrab))
			kit.Tooltip(c, drag, label)
			drag.Drag(panes.Drag{Target: t})
			kit.DragChip(c, drag, a.paneTitle(c, t), func() { ui.Icon(icons.Move).Style(s.FontSize(kit.IconFont)) })
			kit.IconButton(c, icons.Close, i18n.T(c, "close"), 28, false).Key("pane-close").OnClick(a.action(func() { a.closePane(c, t) }))
		})
	})
}
