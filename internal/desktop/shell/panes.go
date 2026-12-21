package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

// workspace is the split workspace's state in the window.
type workspace struct {
	panes.Workspace
	// focus is each pane's focus handle, which a click in it takes.
	focus map[panes.Target]*ui.Element
	// seen is the sidebar's selection the active pane last followed.
	seen string
	// terminals are the main workspace's terminal surfaces, independent of
	// conversation-owned right-panel tabs.
	terminals []WorkspaceTerminal
	// order is the header tabs' opening order: each tab holds its place by
	// its first target here (orderTabs).
	order      []panes.Target
	strip      *ui.ScrollState
	revealed   any
	stripWidth float32
	// groupFocus remembers the last focused member of each split group.
	groupFocus map[panes.Target]panes.Target
	// splits counts the panes split off (Usage).
	splits int
	// enlarged is the conversation floating over the window's body
	// (pane_keys.go), none when zero; its layout stays as it was.
	enlarged panes.Target
	// Keep one placement for the entire build: shortcuts can move a pane
	// after its original control has already bound the focus handle.
	enlargedFrame panes.Target
	enlargedFocus panes.Target
	// created counts the preview's conversations opened by the pane keys
	// (sampleConversation).
	created int
	// hosts are the hosts of the session panes chosen from a host's row in
	// this window. A target is its ID alone, as saved layouts keep it, and two
	// hosts may list a session of one ID; a layout read back has none, so its
	// panes find their sessions by ID as before.
	hosts map[panes.Target]string
	// handover is the pane a selection made in this pass gave the focus to,
	// while the keyboard focus, which moves at the end of the pass, is still
	// in another pane of its group (handOverFocus).
	handover     panes.Target
	pendingFocus panes.Target
}

// handle returns pane t's focus handle.
func (w *workspace) handle(t panes.Target) *ui.Element {
	if w.focus == nil {
		w.focus = map[panes.Target]*ui.Element{}
	}
	h := w.focus[t]
	if h == nil {
		h = new(ui.Element)
		w.focus[t] = h
	}
	return h
}

// handOverFocus gives the keyboard focus to the pane a selection made active
// in this pass, as a tab, a notification or a link opens a session of a split
// whose other pane has the focus; that pane would otherwise take the
// selection back as a click in it does (paneView). Focus elsewhere, as in the
// sidebar, the panel or a field outside the split, stays where it is.
func (a *App) handOverFocus(c *ui.Context) {
	w := &a.panes
	t := w.handover
	if t == (panes.Target{}) || w.Group(t) < 0 {
		w.handover = panes.Target{}
		return
	}
	for _, m := range w.Members(t) {
		if h := w.focus[m]; m != t && h != nil && h.FocusWithin() {
			a.requestPaneFocus(t)
			return
		}
	}
	w.handover = panes.Target{}
}

// dockPane opens a module surface only after a drop has landed.
func (a *App) dockPane(c *ui.Context, e ui.Element, dest panes.Target, content func()) {
	kit.DockDrop(c, e, func(d panes.Drag, z kit.Zone) bool {
		if d.Target.Kind != panes.Session {
			pane := a.workspacePane(d.Target.Kind)
			if pane == nil || d.Open == nil && !pane.Exists(a, d.Target.ID) {
				return false
			}
		}
		return a.canPlacePane(c, dest, d.Target, placement(z))
	}, content, func(d panes.Drag, z kit.Zone) {
		if d.Open != nil && !a.paneExists(d.Target) {
			d.Open(d.Target.ID)
		}
		a.dropPane(c, dest, d.Target, d.Node, placement(z))
		a.Notify()
	})
}

// dropPane puts t on dest at p and gives it the focus. A session row supplies
// its host, while a pane or tab keeps the host it already shows.
func (a *App) dropPane(c *ui.Context, dest, t panes.Target, node string, p panes.Placement) {
	if (t.Kind != panes.Session && !a.paneExists(t)) || (dest.Kind != panes.Session && !a.paneExists(dest)) || !a.panes.Drop(dest, t, p) {
		return
	}
	if a.Page != ConversationPage {
		a.Page = ConversationPage
		a.sidebarPage = ""
	}
	if p != panes.Center {
		a.panes.splits++
	}
	a.panes.bind(t, node)
	a.focusPane(t)
	a.MountPanel()
	a.requestPaneFocus(a.panes.Active)
}

// closePane takes t out of its split: it stands alone again and the focus
// goes to another group member. Modules also release the removed surface.
func (a *App) closePane(c *ui.Context, t panes.Target) {
	w := &a.panes
	if t.Kind != panes.Session {
		a.CloseWorkspacePane(t.Kind, t.ID)
	} else {
		if !w.Detach(t) {
			return
		}
		a.focusPane(w.Active)
	}
	a.requestPaneFocus(w.Active)
}

// mainColumn builds the main column's content; while a single splittable
// surface shows alone (conversation, workspace pane, or a native page exposing
// a WorkspaceTarget), the column takes drops that split it.
func (a *App) mainColumn(c *ui.Context, main ui.Element, _ frame) {
	if a.panes.pendingFocus != a.panes.Active {
		a.panes.pendingFocus = panes.Target{}
	}
	if a.standsAlone() && a.panes.pendingFocus == a.panes.Active {
		a.panes.pendingFocus = panes.Target{}
		a.mainPane.Focus()
	}
	if a.Page == ConversationPage && a.panes.Displayed() == nil {
		if a.panes.Active.Kind == panes.Session && a.Data.Find(a.Sidebar.Selected) != nil {
			dest := session(a.Sidebar.Selected)
			// While the details pane closes, the wider transcript slides behind the
			// sidebar. Keep its paint and pointer targets inside the main column.
			a.dockPane(c, main.Style(s.Overflow(s.ClipX)), dest, func() {
				// Keep the destination width and move only the left margin. A
				// fractional transform here makes the nested scroll and rounded
				// pane clips rasterize a pane-sized mask as the sidebar slides.
				ui.Column().Key("conversation-page").Style(s.Shrink(0), s.Grow(1), s.MinHeight(0),
					s.Dynamic(func() s.Attr {
						f := a.layout()
						if f.mainShift == 0 {
							return s.Width(f.mainWidth)
						}
						return s.Of(s.Width(f.mainWidth), s.MarginLeft(f.mainShift))
					})).Children(func() { a.page(c) })
			})
			return
		}
		if a.panes.Active.Kind != "" && a.panes.Active.Kind != panes.Session && a.paneExists(a.panes.Active) {
			a.dockPane(c, main.Style(s.Overflow(s.ClipX)), a.panes.Active, func() {
				a.page(c)
			})
			return
		}
	}
	if a.Page != ConversationPage {
		if binding, ok := a.nativeWindowBindings[a.Page]; ok && binding.WorkspaceTarget != nil {
			if dest, ok := binding.WorkspaceTarget(); ok && a.paneExists(dest) {
				a.dockPane(c, main.Style(s.Overflow(s.ClipX)), dest, func() {
					a.page(c)
				})
				return
			}
		}
	}
	main.Children(func() { a.page(c) })
}
