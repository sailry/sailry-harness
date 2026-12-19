package shell

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// The focused conversation's keys (settings.Listed). They belong to the
// conversation pane the keyboard focus is in: the conversation standing
// alone in the main column, a split's session pane or the enlarged pane.
// Each pane scopes its keys to its own subtree. A nonempty composer keeps
// Cmd+Shift+arrow for selection; an empty composer can split. With the
// focus in the sidebar, the panel, a terminal or a page they go on to the
// window: Cmd+T then opens the panel's browser as before. Cmd+N and Minimize
// come from the native menu, which takes their keys first, and decide by the
// same focus (focusedConversationPane). Cmd stands for Ctrl off macOS.

// WindowMinimize is the Window menu's Minimize: its key enlarges the focused
// conversation pane in a split, and minimizes the window anywhere else.
const WindowMinimize = "window.minimize"

// splitKeys place a new pane on a side of the focused conversation.
var splitKeys = []struct {
	key ui.Key
	at  panes.Placement
}{{ui.KeyRight, panes.Right}, {ui.KeyLeft, panes.Left}, {ui.KeyUp, panes.Top}, {ui.KeyDown, panes.Bottom}}

// enlargedInset is the enlarged pane's margin inside the window's body.
const enlargedInset = 12

// newConversationFrom opens a fresh conversation where from is, in its
// project or without one, and selects it with the focus in its composer. It
// is never the location's unsent draft, which may be from itself: a new tab
// or split always adds one. Live, the controller creates it
// (Hooks.NewConversationDraft) with the location's composer defaults; the
// preview keeps it in memory as the sidebar's New session does. False when
// none was created.
func (a *App) newConversationFrom(from panes.Target) (panes.Target, bool) {
	if !a.projectsEnabled {
		return panes.Target{}, false
	}
	pr := a.Data.ProjectOf(from.ID)
	before := a.Sidebar.Selected
	switch {
	case a.Hooks.NewConversationDraft != nil:
		a.Hooks.NewConversationDraft(pr)
	case a.Sidebar.Actions == nil:
		a.Sidebar.Selected = a.sampleConversation(pr)
		if pr != nil {
			a.Sidebar.Reveal(pr.ID)
		}
	}
	id := a.Sidebar.Selected
	if id == before || id == from.ID || a.Data.Find(id) == nil {
		return panes.Target{}, false
	}
	a.Page = ConversationPage
	a.Composer(id).Focus()
	return session(id), true
}

// sampleConversation adds an empty conversation to the preview's data, first
// in pr or among those without a project, and returns its ID.
func (a *App) sampleConversation(pr *preview.Project) string {
	w := &a.panes
	w.created++
	cv := &preview.Conversation{Updated: preview.Now, Created: 20000 + w.created}
	if pr != nil {
		cv.ID = fmt.Sprintf("%s/pane-%d", pr.ID, w.created)
		pr.Conversations = append([]*preview.Conversation{cv}, pr.Conversations...)
	} else {
		cv.ID = fmt.Sprintf("chat/pane-%d", w.created)
		a.Data.Unassigned = append([]*preview.Conversation{cv}, a.Data.Unassigned...)
	}
	return cv.ID
}

// newConversationBeside opens a fresh conversation split at p of from, which
// keeps its place and shares. A full workspace takes none: it says so, and
// nothing is created or selected.
func (a *App) newConversationBeside(c *ui.Context, from panes.Target, p panes.Placement) {
	if !a.splitAllowed(c, from, p) {
		return
	}
	if created, ok := a.newConversationFrom(from); ok {
		a.panes.enlarged = panes.Target{}
		a.dropPane(c, from, created, "", p)
	}
}

func (a *App) splitAllowed(c *ui.Context, from panes.Target, side panes.Placement) bool {
	if len(a.panes.Members(from)) >= panes.Limit {
		kit.Toast(c, kit.Failed, i18n.T(c, "pane_limit", "count", strconv.Itoa(panes.Limit)))
		return false
	}
	return a.canSplitPane(c, from, side)
}

// newConversationTab opens a fresh conversation in a tab of its own: what
// showed alone is kept as a tab, as a split group is one already.
func (a *App) newConversationTab(from panes.Target) {
	w := &a.panes
	created, ok := a.newConversationFrom(from)
	if !ok {
		return
	}
	w.enlarged = panes.Target{}
	if w.Group(from) < 0 {
		w.Keep(from)
	}
	w.Keep(created)
	a.focusPane(created)
}

// followEnlarged puts the enlarged pane back once it is no longer the active
// conversation, as another one is chosen or the page changes.
func (a *App) followEnlarged() {
	w := &a.panes
	if e := w.enlarged; e != (panes.Target{}) && (a.Page != ConversationPage || w.Active != e || w.Group(e) < 0 || !a.paneExists(e)) {
		w.enlarged = panes.Target{}
	}
}

// minimize is the Window menu's Minimize: in a focused split conversation its
// key enlarges the pane; anywhere else, and under a dialog, the window
// minimizes as the system item would.
func (a *App) minimize(c *ui.Context) {
	if !a.dialog() {
		if t, ok := a.focusedConversationPane(c); ok && a.panes.Group(t) >= 0 {
			a.toggleEnlarged(c, t)
			return
		}
	}
	if a.minimizeWindow != nil {
		a.minimizeWindow()
	}
}
