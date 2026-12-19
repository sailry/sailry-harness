package shell

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

const workspaceGroupSize = 28
const workspaceGroupGap = 4

// rememberGroupFocus keeps a group's focused pane while another group or a
// standalone view shows. Member keys survive tree copies and split resizing;
// membership is checked again before a remembered pane receives focus.
func (a *App) rememberGroupFocus(t panes.Target) {
	w := &a.panes
	if w.Group(t) < 0 {
		return
	}
	if w.groupFocus == nil {
		w.groupFocus = map[panes.Target]panes.Target{}
	}
	for _, member := range w.Members(t) {
		w.groupFocus[member] = t
	}
}

// workspaceGroupTarget returns the pane to focus when a group is selected.
func (a *App) workspaceGroupTarget(group *panes.Node) panes.Target {
	members := group.Targets()
	w := &a.panes
	for _, member := range members {
		if remembered, ok := w.groupFocus[member]; ok && w.Group(remembered) == w.Group(member) {
			return remembered
		}
	}
	return members[0]
}

// headerTab is a tab of the title band: a split group, or a session or
// terminal standing alone. A session's tab is open until it is closed; an
// independent terminal's is kept or passing.
type headerTab struct {
	group *panes.Node // a split group's, nil for one standing alone
	index int         // the group's place in the workspace
	alone panes.Target
	// kept is a tab open until closed; a terminal's passing tab names the
	// terminal shown alone, in italics, and goes with it.
	kept, shown bool
	title       string
}

func (t headerTab) key() any {
	if t.group != nil {
		return t.group
	}
	return t.alone
}

// targets are the panes a tab shows: a group's, or the one standing alone.
func (t headerTab) targets() []panes.Target {
	if t.group != nil {
		return t.group.Targets()
	}
	return []panes.Target{t.alone}
}

// tabPlace is a tab's place in the workspace's tab order: its first target
// there, or -1 before orderTabs gives it one.
func (a *App) tabPlace(t headerTab) int {
	members := t.targets()
	return slices.IndexFunc(a.panes.order, func(o panes.Target) bool { return slices.Contains(members, o) })
}

// moveTab puts the tab keyed source before target, or after it, by moving
// the source's entry in the tab order, which the window's preferences keep.
func (a *App) moveTab(tabs []headerTab, source any, target headerTab, after bool) {
	from := slices.IndexFunc(tabs, func(t headerTab) bool { return t.key() == source })
	if from < 0 || source == target.key() {
		return
	}
	src, dst := a.tabPlace(tabs[from]), a.tabPlace(target)
	if src < 0 || dst < 0 {
		return
	}
	w := &a.panes
	moved, anchor := w.order[src], w.order[dst]
	out := slices.Delete(slices.Clone(w.order), src, src+1)
	at := slices.Index(out, anchor)
	if after {
		at++
	}
	w.order = slices.Insert(out, at, moved)
}

// headerTabs are the conversation page's tabs, as an editor's, in the
// order they opened: the open ones, a passing one for a terminal shown alone
// otherwise, and the split groups. A session shown without having been
// opened, as a selection the window fell back to, has none. With nothing to
// show the band shows the title. An open target that joined a group shows in
// its group's tab, and one not loaded yet is left out until it is.
func (a *App) headerTabs(c *ui.Context) []headerTab {
	w := &a.panes
	if a.Page != ConversationPage {
		return nil
	}
	var kept []panes.Target
	for _, t := range w.Kept {
		if w.Group(t) < 0 && a.paneExists(t) {
			kept = append(kept, t)
		}
	}
	var alone panes.Target
	if w.Displayed() == nil && a.paneExists(w.Active) {
		alone = w.Active
	}
	tabs := make([]headerTab, 0, len(kept)+1+len(w.Groups))
	for _, t := range kept {
		tabs = append(tabs, headerTab{alone: t, kept: true, shown: t == alone, title: a.paneTitle(c, t)})
	}
	if a.HasWorkspacePane(alone.Kind) && !slices.Contains(kept, alone) {
		tabs = append(tabs, headerTab{alone: alone, shown: true, title: a.paneTitle(c, alone)})
	}
	active := w.Group(w.Active)
	for i, group := range w.Groups {
		tabs = append(tabs, headerTab{group: group, index: i, shown: i == active, title: a.groupTitle(c, group)})
	}
	if len(tabs) == 0 {
		return nil
	}
	a.orderTabs(tabs)
	return tabs
}

// OpenWorkspacePane focuses an existing surface supplied by a module.
func (a *App) OpenWorkspacePane(kind panes.Kind, id string) bool {
	if !a.projectsEnabled {
		return false
	}
	pane := a.workspacePane(kind)
	if pane == nil || id == "" || !pane.Exists(a, id) {
		return false
	}
	a.Navigate(ConversationPage)
	a.panes.seen = a.Sidebar.Selected
	a.focusPane(panes.Target{Kind: kind, ID: id})
	return true
}

// KeepWorkspacePane retains the module surface's tab when another tab is selected.
func (a *App) KeepWorkspacePane(kind panes.Kind, id string) {
	if pane := a.workspacePane(kind); pane != nil && id != "" && pane.Exists(a, id) {
		a.panes.Keep(panes.Target{Kind: kind, ID: id})
	}
}

// OpenConversation opens session id as the user asked for it, from a sidebar
// row, a link, search, a notification or another page: it shows on the
// conversation page, in its split group when it is in one, and otherwise has
// a tab until that is closed. A selection the window falls back to when data
// changes is no open and adds no tab, so closing the last tab stays closed.
func (a *App) OpenConversation(id string) {
	node := ""
	if a.Sidebar.Selected == id {
		node = a.Sidebar.SelectedNode()
	}
	a.OpenConversationOn(node, id)
}

// OpenConversationOn resolves an explicit session on its source Node. Stale
// links open the same editable draft as the sidebar's New session button.
func (a *App) OpenConversationOn(node, id string) {
	defer a.Notify()
	if id != "" {
		for _, page := range a.nativePages {
			binding, ok := a.nativeWindowBindings[page.Page]
			if !ok || binding.OpenSession == nil || a.DemoOn() && !page.SupportsDemo {
				continue
			}
			if binding.OpenSession(node, id) {
				return
			}
		}
	}
	if !a.projectsEnabled {
		return
	}
	a.Page = ConversationPage
	if cv := a.Data.Resolve(node, id); cv == nil || node != "" && cv.Node != node {
		if node != "" && a.Hooks.OpenDraftOn != nil {
			a.Hooks.OpenDraftOn(node)
		} else {
			a.Sidebar.NewChat()
		}
		return
	}
	a.Sidebar.SelectOn(node, id)
	a.Sidebar.Acknowledge(a.SelectedConversation())
	target := session(id)
	if a.panes.Active != target {
		// Following the same sidebar selection can switch away from a module pane.
		a.panes.seen = ""
	}
	a.openTab(target)
}

// HasConversationTab excludes passive sidebar selections and auxiliary panes.
func (a *App) HasConversationTab(id string) bool {
	t := session(id)
	return a.panes.Group(t) >= 0 || slices.Contains(a.panes.Kept, t)
}

// openTab gives session t a tab of its own, once: a loaded session standing
// alone. One in a split group is reached by the group's tab.
func (a *App) openTab(t panes.Target) {
	if a.Data.Find(t.ID) != nil && a.panes.Group(t) < 0 {
		a.panes.Keep(t)
	}
}

// orderTabs sorts the tabs by the order they opened in: each holds its
// place by its first target in the workspace's order, and a new one goes
// after the others. A group made of tabs takes the first one's place. The
// places of tabs gone are forgotten, so one that opens again comes last,
// except a kept tab's or a saved group's not loaded yet, which come back.
func (a *App) orderTabs(tabs []headerTab) {
	w := &a.panes
	place := a.tabPlace
	for _, t := range tabs {
		if place(t) < 0 {
			w.order = append(w.order, t.targets()[0])
		}
	}
	slices.SortStableFunc(tabs, func(x, y headerTab) int { return place(x) - place(y) })
	used := map[panes.Target]bool{}
	for _, t := range tabs {
		used[w.order[place(t)]] = true
	}
	var saved []panes.Target
	for _, g := range w.Saved() {
		saved = append(saved, g.Targets()...)
	}
	w.order = slices.DeleteFunc(w.order, func(o panes.Target) bool {
		return !used[o] && (a.paneExists(o) || !slices.Contains(w.Kept, o) && !slices.Contains(saved, o))
	})
}

// groupTabMax is a tab's widest; tabChrome what a tab adds to its text:
// the padding and one split icon, resource icon or session status.
const (
	groupTabMax = 220
	tabChrome   = 8 + 8 + kit.IconFont + 6 + kit.StripTabTextPadding
)

// groupTitle names a split group by its panes' titles, in order.
func (a *App) groupTitle(c *ui.Context, group *panes.Node) string {
	var titles []string
	for _, t := range group.Targets() {
		titles = append(titles, a.paneTitle(c, t))
	}
	return strings.Join(titles, " · ")
}

// standsAlone reports whether a session stands alone in the main column of
// the conversation page, with a tab of its own or as the selection the
// window fell back to. Its pane keys work either way.
func (a *App) standsAlone() bool {
	return a.Page == ConversationPage && a.panes.Displayed() == nil && a.panes.Active.Kind == panes.Session
}

// tabClosable reports whether ⌘W in the main column closes the shown tab:
// a loaded session standing alone that has one. A session shown without a
// tab leaves the key to whatever else closes, and in a split each pane takes
// it and leaves the split first.
func (a *App) tabClosable() bool {
	t := a.panes.Active
	return a.standsAlone() && slices.Contains(a.panes.Kept, t) && a.paneExists(t)
}

// ForgetSession clears the tab, tab order entry and saved split position when
// the Node confirms deletion or the window discards a local draft.
func (a *App) ForgetSession(id string) {
	t := session(id)
	w := &a.panes
	w.Forget(t)
	w.order = slices.DeleteFunc(w.order, func(o panes.Target) bool { return o == t })
	delete(w.groupFocus, t)
	for member, focused := range w.groupFocus {
		if focused == t {
			delete(w.groupFocus, member)
		}
	}
	delete(w.focus, t)
	delete(w.hosts, t)
	if a.Messages != nil {
		a.Messages.Forget(id)
	}
}

// HasDraft reports whether the window currently retains the given composer state.
func (a *App) HasDraft(state *composer.State) bool {
	if state == nil {
		return false
	}
	for _, draft := range a.drafts {
		if draft == state {
			return true
		}
	}
	return false
}

// closeHeaderTab closes a session's or terminal's tab, and when it is the one
// shown the next tab, or else the one before, shows. With none left the
// session stays shown under the plain title; nothing opens it again until
// the user does.
func (a *App) closeHeaderTab(c *ui.Context, t headerTab, tabs []headerTab) {
	if a.HasWorkspacePane(t.alone.Kind) {
		a.CloseWorkspacePane(t.alone.Kind, t.alone.ID)
	} else {
		a.panes.Release(t.alone)
	}
	if !t.shown {
		return
	}
	at := slices.IndexFunc(tabs, func(o headerTab) bool { return o.key() == t.key() })
	switch {
	case at+1 < len(tabs):
		a.showTab(c, tabs[at+1])
	case at > 0:
		a.showTab(c, tabs[at-1])
	}
}
