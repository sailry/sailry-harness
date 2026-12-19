package shell

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// workspace is the split workspace's state in the window.
type workspace struct {
	panes.Workspace
	// focus is each pane's focus handle, which a click in it takes.
	focus map[panes.Target]*ui.Handle
	// seen is the sidebar's selection the active pane last followed.
	seen string
	// terminals are the main workspace's terminal surfaces, independent of
	// conversation-owned right-panel tabs.
	terminals []WorkspaceTerminal
	// order is the header tabs' opening order: each tab holds its place by
	// its first target here (orderTabs).
	order []panes.Target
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
	handover panes.Target
}

// bind makes session pane t show its session of host node; an empty node
// keeps the host it has.
func (w *workspace) bind(t panes.Target, node string) {
	if t.Kind != panes.Session || node == "" {
		return
	}
	if w.hosts == nil {
		w.hosts = map[panes.Target]string{}
	}
	w.hosts[t] = node
}

// handle returns pane t's focus handle.
func (w *workspace) handle(t panes.Target) *ui.Handle {
	if w.focus == nil {
		w.focus = map[panes.Target]*ui.Handle{}
	}
	h := w.focus[t]
	if h == nil {
		h = new(ui.Handle)
		w.focus[t] = h
	}
	return h
}

// session is a session's pane target.
func session(id string) panes.Target { return panes.Target{Kind: panes.Session, ID: id} }

// placement is the model's placement of a dock zone.
func placement(z kit.Zone) panes.Placement {
	return [...]panes.Placement{kit.ZoneCenter: panes.Center, kit.ZoneLeft: panes.Left, kit.ZoneRight: panes.Right,
		kit.ZoneTop: panes.Top, kit.ZoneBottom: panes.Bottom}[z]
}

// followPanes keeps the workspace in step with the window: a session chosen
// in the sidebar becomes the active pane, and panes whose session or terminal
// surface is gone leave their group.
func (a *App) followPanes() {
	w := &a.panes
	w.handover = panes.Target{}
	// A row of another host's session of the selected ID is a new choice too:
	// its pane shows that host's session from then on.
	if node := a.Sidebar.SelectedNode(); a.Sidebar.Selected != w.seen || node != "" && node != w.hosts[session(w.seen)] {
		w.seen = a.Sidebar.Selected
		w.bind(session(w.seen), node)
		from := w.Active
		a.focusPane(session(w.seen))
		if w.Active != from {
			w.handover = w.Active
		}
	}
	a.prunePanes()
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
		if h := w.focus[m]; m != t && h != nil && c.FocusWithin(*h) {
			w.handle(t).Focus(c)
			return
		}
	}
	w.handover = panes.Target{}
}

// prunePanes removes closed module surfaces. A session may not be loaded
// yet, as a remote host's before it connects: its pane is held and comes back
// with it (panes.Follow).
func (a *App) prunePanes() {
	w := &a.panes
	w.Follow(func(t panes.Target) bool { return t.Kind != panes.Session || a.paneExists(t) })
	if len(w.Groups) > 0 {
		w.Prune(a.paneExists)
	}
	if w.Active.Kind != panes.Session && !a.paneExists(w.Active) {
		a.focusPane(session(a.Sidebar.Selected))
	}
	a.followEnlarged()
}

// paneExists reports whether the target is available in this window.
func (a *App) paneExists(t panes.Target) bool {
	if t.Kind != panes.Session {
		pane := a.workspacePane(t.Kind)
		return pane != nil && pane.Exists(a, t.ID)
	}
	if node := a.panes.hosts[t]; node != "" {
		// A pane of a host that is away is held for it, not given another
		// host's session of its ID.
		return a.Data.FindOn(node, t.ID) != nil
	}
	return a.Data.Find(t.ID) != nil
}

// SelectedConversation is the sidebar's selection on the host it was chosen
// on, as a row or a row's drop chose it, or by its ID alone when none was
// named: two hosts may list a session of one ID.
func (a *App) SelectedConversation() *viewmodel.Conversation {
	return a.Data.Resolve(a.Sidebar.SelectedNode(), a.Sidebar.Selected)
}

// paneSession is session pane t's conversation: the one of the host its pane
// was chosen on, focused or not. A target is its ID alone, as saved layouts
// keep it; without a host the selected one's is on the host it was chosen on,
// any other the first of its ID.
func (a *App) paneSession(t panes.Target) *viewmodel.Conversation {
	if t.Kind != panes.Session {
		return nil
	}
	if node := a.panes.hosts[t]; node != "" {
		return a.Data.FindOn(node, t.ID)
	}
	if t.ID == a.Sidebar.Selected {
		return a.SelectedConversation()
	}
	return a.Data.Find(t.ID)
}

// focusPane makes t the active pane: a session's becomes the sidebar's
// selection, as focus_pane opens its session scope, on the host the pane was
// chosen on. A pane without one keeps the selection's host while it names the
// same session.
func (a *App) focusPane(t panes.Target) {
	w := &a.panes
	a.rememberGroupFocus(w.Active)
	w.Active = t
	a.rememberGroupFocus(t)
	if t.Kind == panes.Session {
		if node := w.hosts[t]; a.Sidebar.Selected != t.ID || node != "" && a.Sidebar.SelectedNode() != node {
			a.Sidebar.SelectOn(node, t.ID)
		}
		w.seen = t.ID
	}
}

// FocusedConversation is the conversation receiving main-workspace actions,
// empty while a module surface or another page is focused.
func (a *App) FocusedConversation() string {
	if a.Page != ConversationPage || a.panes.Active.Kind != "" && a.panes.Active.Kind != panes.Session {
		return ""
	}
	if a.panes.Displayed() != nil {
		return a.panes.Active.ID
	}
	return a.Sidebar.Selected
}

// findTarget is the conversation Find in conversation searches: the selected
// one alone, the focused pane's in a split, and none while that pane is a
// terminal.
func (a *App) findTarget() string { return a.FocusedConversation() }

// Vertically stacked children share the same width. Side-by-side groups
// need the sum of their children's widths and all intervening handles.
func paneMinWidth(n *panes.Node, gap float32) float32 {
	if n.Leaf() {
		return MainMin
	}
	var width float32
	for i, child := range n.Children {
		childWidth := paneMinWidth(child, gap)
		if n.Axis == panes.Column {
			width = max(width, childWidth)
		} else {
			if i > 0 {
				width += gap
			}
			width += childWidth
		}
	}
	return width
}

// Drop replaces edited trees without mutating existing nodes. Dry-run the
// placement before opening a draft or a module, including moves within a group.
func (a *App) canPlacePane(c *ui.Context, dest, target panes.Target, side panes.Placement) bool {
	if side == panes.Center {
		return a.panes.CanDrop(dest, target, side)
	}
	trial := a.panes.Workspace
	trial.Groups = slices.Clone(trial.Groups)
	if !trial.Drop(dest, target, side) {
		return false
	}
	return paneMinWidth(trial.Displayed(), cardGap/c.Zoom()) <= a.mainLayoutWidth+2
}

func (a *App) canSplitPane(c *ui.Context, dest panes.Target, side panes.Placement) bool {
	// The new target has no identity until its owner creates it.
	if a.canPlacePane(c, dest, panes.Target{Kind: dest.Kind}, side) {
		return true
	}
	kit.Toast(c, kit.Failed, i18n.T(c, "pane_too_narrow"))
	return false
}

// dockPane opens a module surface only after a drop has landed.
func (a *App) dockPane(c *ui.Context, e ui.Element, dest panes.Target, content func()) {
	d, z, ok := kit.DockDrop(c, e, func(d panes.Drag, z kit.Zone) bool {
		if d.Target.Kind != panes.Session {
			pane := a.workspacePane(d.Target.Kind)
			if pane == nil || d.Open == nil && !pane.Exists(a, d.Target.ID) {
				return false
			}
		}
		return a.canPlacePane(c, dest, d.Target, placement(z))
	}, content)
	if !ok {
		return
	}
	if d.Open != nil && !a.paneExists(d.Target) {
		d.Open(d.Target.ID)
	}
	a.dropPane(c, dest, d.Target, d.Node, placement(z))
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
	a.panes.handle(a.panes.Active).Focus(c)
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
	if w.Group(w.Active) >= 0 {
		w.handle(w.Active).Focus(c)
	} else {
		a.mainPane.Focus(c)
	}
}

// CloseWorkspacePane releases a module surface and its placement in this window.
func (a *App) CloseWorkspacePane(kind panes.Kind, id string) {
	t := panes.Target{Kind: kind, ID: id}
	pane := a.workspacePane(t.Kind)
	if pane == nil {
		return
	}
	w := &a.panes
	next := w.Active
	if next == t {
		next = session(a.Sidebar.Selected)
		for _, member := range w.Members(t) {
			if member != t {
				next = member
				break
			}
		}
	}
	w.Forget(t)
	delete(w.focus, t)
	maps.DeleteFunc(w.groupFocus, func(member, focused panes.Target) bool { return member == t || focused == t })
	a.dropPanePanel(t)
	if pane.Exists(a, t.ID) {
		pane.Close(a, t.ID)
	}
	a.focusPane(next)
}

// mainColumn builds the main column's content; while a single splittable
// surface shows alone (conversation, workspace pane, or a native page exposing
// a WorkspaceTarget), the column takes drops that split it.
func (a *App) mainColumn(c *ui.Context, main ui.Element, f frame) {
	if a.Page == ConversationPage && a.panes.Displayed() == nil {
		if a.panes.Active.Kind == panes.Session && a.Data.Find(a.Sidebar.Selected) != nil {
			dest := session(a.Sidebar.Selected)
			// While the details pane closes, the wider transcript slides behind the
			// sidebar. Keep its paint and pointer targets inside the main column.
			a.dockPane(c, main.ClipX(), dest, func() {
				// Keep the destination width and move only the left margin. A
				// fractional transform here makes the nested scroll and rounded
				// pane clips rasterize a pane-sized mask as the sidebar slides.
				ui.Column(c.Key("conversation-page")).Width(f.mainWidth).Shrink(0).Grow(1).MinHeight(0).
					MarginLeft(f.mainShift).Children(func() { a.page(c) })
			})
			return
		}
		if a.panes.Active.Kind != "" && a.panes.Active.Kind != panes.Session && a.paneExists(a.panes.Active) {
			a.dockPane(c, main.ClipX(), a.panes.Active, func() {
				a.page(c)
			})
			return
		}
	}
	if a.Page != ConversationPage {
		if binding, ok := a.nativeWindowBindings[a.Page]; ok && binding.WorkspaceTarget != nil {
			if dest, ok := binding.WorkspaceTarget(); ok && a.paneExists(dest) {
				a.dockPane(c, main.ClipX(), dest, func() {
					a.page(c)
				})
				return
			}
		}
	}
	main.Children(func() { a.page(c) })
}

// split builds the displayed group or standalone module surface.
// A transcript in a split has no navigation rail.
func (a *App) split(c *ui.Context) bool {
	g := a.panes.Displayed()
	a.Messages.Split = g != nil
	if g == nil {
		if t := a.panes.Active; t.Kind != panes.Session && a.paneExists(t) {
			// Alone, the surface fills the page: the title bar already names
			// it, so it has no pane header.
			a.paneView(c, t, false)
			return true
		}
		return false
	}
	// A restored layout or a narrower window must not squeeze existing
	// panes below their minimum or discard any conversations.
	gap := cardGap / c.Zoom()
	width := a.mainLayoutWidth + 2 // Split cards own their borders.
	if required := paneMinWidth(g, gap); required > width {
		ui.ScrollHorizontal(c.Key("split-overflow")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			ui.Column(c.Key("split-content")).Width(required).FillHeight().Shrink(0).Children(func() {
				a.paneNode(c, g)
			})
		})
	} else {
		a.paneNode(c, g)
	}
	return true
}

// paneNode builds a tree node: a pane, or Kit's dock split of its
// children, each keyed by its first pane so it keeps its state as the
// tree changes around it.
func (a *App) paneNode(c *ui.Context, n *panes.Node) {
	if n.Leaf() {
		a.paneView(c, n.Target, true)
		return
	}
	gap := cardGap / c.Zoom()
	keys := make([]any, len(n.Children))
	minimums := make([]float32, len(n.Children))
	for i, ch := range n.Children {
		keys[i] = ch.Targets()[0]
		minimums[i] = paneMinWidth(ch, gap)
	}
	kit.DockSplit(c, n.Axis == panes.Column, gap, n.Sizes, minimums, keys, func(i int) {
		a.paneNode(c, n.Children[i])
	})
}

// paneTitle is what a pane's header and its drag preview show: the
// title of the conversation or registered module surface.
func (a *App) paneTitle(c *ui.Context, t panes.Target) string {
	if pane := a.workspacePane(t.Kind); pane != nil {
		return pane.Title(a, c, t.ID)
	}
	if cv := a.paneSession(t); cv != nil {
		return sidebar.Title(c, cv)
	}
	return ""
}

// paneView is one pane of a split: focused by a click in it, closed by ⌘W in
// it, its optional header over its content, and the zones that take drops.
func (a *App) paneView(c *ui.Context, t panes.Target, header bool) {
	w := &a.panes
	h := w.handle(t)
	col := ui.Column(c.Key(t)).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	if header {
		col = a.contentCard(c, col)
	}
	if w.enlargedFrame == t {
		// The pane floats over the body (enlargedPane), which binds its
		// focus; its slot keeps the split's shares.
		col.Children(func() { a.enlargedSlot(c, t) })
		return
	}
	a.pane(c, col, h, true, func() { a.closePane(c, t) })
	if t.Kind != panes.Session && !a.paneExists(t) {
		// ⌘W released the module surface in this build; its callbacks must
		// not see the closed ID.
		return
	}
	active := w.Active
	if t.Kind == panes.Session {
		a.paneKeys(c, col, t)
	}
	// A pane ⌘W just closed still has the focus in this build; the focus
	// goes to the group's next pane, not back to it. So does a pane the
	// selection just left (handOverFocus).
	if w.Active == active && w.Active != t && w.handover != w.Active && w.Group(t) >= 0 && c.FocusWithin(*h) {
		a.focusPane(t)
		a.Sidebar.Acknowledge(a.paneSession(t))
	}
	pane := a.workspacePane(t.Kind)
	if pane != nil && pane.Split != nil {
		var side panes.Placement
		switch {
		case col.Shortcut(ui.Cmd|ui.Shift, ui.KeyD):
			side = panes.Bottom
		case col.Shortcut(ui.Cmd, ui.KeyD):
			side = panes.Right
		}
		if side != panes.Center && len(w.Members(t)) < panes.Limit && a.canSplitPane(c, t, side) {
			if id, ok := pane.Split(a, t.ID); ok {
				a.dropPane(c, t, panes.Target{Kind: t.Kind, ID: id}, "", side)
			}
		}
	}
	a.dockPane(c, col, t, func() {
		if header {
			a.paneHeader(c, t)
		}
		if pane != nil {
			// The header's close button may have released the surface above.
			if pane.Exists(a, t.ID) {
				pane.Render(a, c, t.ID)
			}
			return
		}
		if cv := a.paneSession(t); cv != nil {
			a.conversation(c, cv, *h)
		}
	})
}

// paneHeader is a pane's header in a split: the title, conversation actions,
// then its drag handle and close button.
func (a *App) paneHeader(c *ui.Context, t panes.Target) {
	p := theme.Of(c)
	title := a.paneTitle(c, t)
	active := a.panes.Active == t
	ink := p.MutedForeground
	if active {
		ink = p.Foreground
	}
	header := ui.Row(c.Key("pane-header")).Height(mainHeaderHeight).Shrink(0).PaddingX(14).Gap(4).AlignItems(ui.Center).ClipX()
	header.Children(func() {
		if pane := a.workspacePane(t.Kind); pane != nil && pane.HeaderTitle != nil {
			ui.Row(c.Key("identity")).Grow(1).MinWidth(0).ClipX().Children(func() { pane.HeaderTitle(a, c, t.ID) })
		} else {
			ui.Text(c, title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextColor(ink)
		}
		// The band has no Find or overview over a split, where they would
		// name no pane: each conversation's are here, acting on it alone.
		if t.Kind == panes.Session {
			a.conversationActions(c, a.paneSession(t), 28)
			a.paneSizeButton(c, t, false)
		} else {
			if pane := a.workspacePane(t.Kind); pane != nil && pane.HeaderActions != nil {
				pane.HeaderActions(a, c, t.ID, 28)
			}
			a.paneSizeButton(c, t, false)
		}
		drag := kit.IconButton(c.Key("pane-drag"), icons.Move, i18n.T(c, "pane_drag"), 28, false).Cursor(ui.CursorGrab)
		drag.Drag(panes.Drag{Target: t})
		kit.DragChip(c, drag, title)
		kit.IconButton(c.Key("pane-close"), icons.Close, i18n.T(c, "close"), 28, false).
			OnClick(func() { a.closePane(c, t) })
	})
}
