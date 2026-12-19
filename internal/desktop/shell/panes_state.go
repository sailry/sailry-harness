package shell

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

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
	a.Notify()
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
