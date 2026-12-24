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
	if h := w.focus[t]; h != nil && h.Valid() {
		w.pendingFocus = panes.Target{}
		h.Focus()
	} else if a.standsAlone() {
		a.mainPane.Focus()
	}
}

// Keep the leaf cards in one keyed list. Moving from one to several panes,
// or collapsing a nested split, changes placement and dividers only.
func (a *App) split(c *ui.Context, main ui.Element) {
	tree := ui.NewMemo(func() *panes.Node { a.Observe(); return a.panes.Displayed() })
	alone := ui.NewMemo(func() bool { return tree.Get() == nil })
	zoom := a.splitZoom
	viewport := ui.Row().Key("split-overflow").Style(s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch))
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
		layout := &splitLayout{panes: make(map[panes.Target]ui.Element)}
		content := ui.Column().Key("split-content").Style(s.Shrink(0), s.Width(func() float32 {
			// Element.Size follows the previous frame. Use the same live geometry
			// as the sidebar motion so the card and its content resize together.
			f := a.layout()
			w := max(0, f.mainWidth+2*f.mainShift) + 2 // Include both card borders.
			if n := tree.Get(); n != nil && zoom.Get() == (panes.Target{}) {
				return max(w, paneMinWidth(n, gap.Get()))
			}
			return w
		})).Placer(layout)
		ui.Effect(func() {
			layout.gap, layout.zoom = gap.Get(), zoom.Get()
			content.Relayout()
		})
		content.Children(func() {
			ui.DynamicOn(tree.Get, func(n *panes.Node) {
				layout.root = nil
				if n != nil {
					layout.root = a.splitBranch(c, n, gap.Get, content)
				}
				content.Relayout()
			})
			sources := func() []paneSource {
				a.Observe()
				targets := a.panes.Members(a.panes.Active)
				out := make([]paneSource, len(targets))
				for i, t := range targets {
					out[i] = a.paneSource(t)
				}
				return out
			}
			ui.For(sources, func(src paneSource) paneSource { return src }, func(src paneSource) {
				t := src.target
				col := a.paneView(c, t, alone.Get, main)
				col.Hidden(func() bool { z := zoom.Get(); return z != (panes.Target{}) && z != t })
				layout.panes[t] = col
				ui.OnCleanup(func() {
					if layout.panes[t] == col {
						delete(layout.panes, t)
					}
				})
			})
		})
	})
}

type splitLayout struct {
	root  *splitBranch
	panes map[panes.Target]ui.Element
	gap   float32
	zoom  panes.Target
}

type splitBranch struct {
	target   panes.Target
	track    kit.DockTrack
	handles  []ui.Element
	children []*splitBranch
	nodes    []*panes.Node
}

func (a *App) splitBranch(c *ui.Context, n *panes.Node, gap func() float32, content ui.Element) *splitBranch {
	b := &splitBranch{target: n.Target, nodes: n.Children}
	if n.Leaf() {
		return b
	}
	b.track = kit.DockTrack{Vertical: n.Axis == panes.Column, Sizes: n.Sizes, Minimums: make([]float32, len(n.Children))}
	zoom := a.splitZoom
	for i, child := range n.Children {
		if i > 0 {
			h := kit.DockHandle(c, b.track.Vertical, gap, i, func() bool { return zoom.Get() != (panes.Target{}) }, func(delta float32) bool {
				if zoom.Peek() != (panes.Target{}) || !b.track.Resize(i, delta) {
					return false
				}
				content.Relayout()
				return true
			}, []func(){a.Notify}).Key(child)
			b.handles = append(b.handles, h)
		}
		b.children = append(b.children, a.splitBranch(c, child, gap, content))
	}
	return b
}

func (*splitLayout) ContentSize() (float32, float32) { return 0, 0 }
func (l *splitLayout) Place(w, h float32) {
	if l.root == nil || l.zoom != (panes.Target{}) {
		for t, col := range l.panes {
			if l.root == nil || t == l.zoom {
				col.Place(0, 0, w, h)
			}
		}
		return
	}
	l.place(l.root, 0, 0, w, h)
}
func (l *splitLayout) place(b *splitBranch, x, y, w, h float32) {
	if len(b.children) == 0 {
		l.panes[b.target].Place(x, y, w, h)
		return
	}
	track := &b.track
	length := w
	if track.Vertical {
		length = h
	} else {
		for i, n := range b.nodes {
			track.Minimums[i] = paneMinWidth(n, l.gap)
		}
	}
	track.Room = max(0, length-float32(len(b.handles))*l.gap)
	shares := track.Shares()
	for i, ch := range b.children {
		if i > 0 {
			if track.Vertical {
				b.handles[i-1].Place(x, y, w, l.gap)
				y += l.gap
			} else {
				b.handles[i-1].Place(x, y, l.gap, h)
				x += l.gap
			}
		}
		extent := track.Room * shares[i]
		if track.Vertical {
			l.place(ch, x, y, w, extent)
			y += extent
		} else {
			l.place(ch, x, y, extent, h)
			x += extent
		}
	}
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

func (a *App) paneView(c *ui.Context, t panes.Target, alone func() bool, main ui.Element) ui.Element {
	w := &a.panes
	col := ui.Column().Key(t).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch))
	col = a.contentCard(c, col)
	handle := w.handle(t)
	a.pane(c, col, handle, func() bool { return w.Group(t) >= 0 || t.Kind != panes.Session }, func() { a.closePane(c, t) })
	ui.OnCleanup(func() {
		if w.focus[t] == handle && (*handle == col || !handle.Valid()) {
			delete(w.focus, t)
		}
	})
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
		ui.DynamicOn(alone, func(single bool) {
			if single {
				a.mainPane = col
				a.mainHeader(c)
			} else {
				a.mainPane = main
				a.paneHeader(c, t)
			}
		})
		if pane != nil {
			if pane.Exists(a, t.ID) {
				pane.Render(a, c, t.ID)
			}
		} else if cv := a.paneSession(t); cv != nil {
			ui.Column().Key("page-content").Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
				ui.Column().Key("conversation-page").Style(s.Shrink(0), s.Grow(1), s.MinHeight(0), s.Dynamic(func() s.Attr {
					if !alone() {
						return s.Width(s.Fill)
					}
					f := a.layout()
					return s.Of(s.Width(f.mainWidth), s.MarginLeft(f.mainShift))
				})).Children(func() { a.conversation(c, cv, col) })
			})
		}
	})
	return col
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
