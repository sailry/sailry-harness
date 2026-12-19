package shell

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

// The right panel belongs to the pane it shows beside, as the reference's
// session_scope/panels.rs: each conversation, and each main terminal pane,
// has its own tabs, its shown tab and whether its column is open and how
// wide. The panel's State holds the active pane's; the others wait here and
// come back with their pane. Files and diffs stay the project's
// (panel.State.Sync).

// ConversationPanel is a pane's panel while another pane is shown, and in the
// saved window state.
type ConversationPanel struct {
	Tabs   []panel.Tab `json:"tabs,omitempty"`
	Active panel.Tab   `json:"active"`
	Open   bool        `json:"open,omitempty"`
	// Width is the column's width when the conversation was left, 0 for the
	// window's.
	Width   float32        `json:"width,omitempty"`
	History []panel.Tab    `json:"-"`
	project *panel.Project // mounted workspace, when known
}

// conversationPanels are the window's panels by owner: a conversation's ID,
// or a main terminal pane's terminalPanel key.
type conversationPanels struct {
	// mounted is the owner whose panel the State holds, "" before the first
	// one.
	mounted        string
	parked         map[string]*ConversationPanel
	project        *panel.Project
	moduleProjects map[string]*panel.Project
	focusMain      bool
	// pendingCloses holds the origin of a confirmed asynchronous tab close.
	pendingCloses map[panel.Tab]string

	// Split-group merged right panel state. Underlying tabs remain stored
	// strictly per-owner in parked[owner]; while a split is displayed, the
	// strip merges all members' tabs and attributes each tab to its owner.
	splitMounted     bool
	splitGroupKey    string
	splitMembers     []string
	splitActiveOwner string
	openingOwner     string // explicit host during a scoped open
	tabOwners        map[panel.Tab]string
	tabSharedOwners  map[panel.Tab][]string
	splitGroups      map[string]*splitGroupPanel
}

type splitGroupPanel struct {
	Open    bool
	Width   float32
	Active  panel.Tab
	History []panel.Tab
}

func ownerKey(t panes.Target) string {
	if t.Kind == panes.Session || t.Kind == "" {
		return t.ID
	}
	return panePanelKey(t)
}

func splitPanelGroupKey(members []string) string {
	sorted := slices.Clone(members)
	slices.Sort(sorted)
	return strings.Join(sorted, "\x00")
}

// Keep the history of background splits and splits held for offline hosts.
func (a *App) pruneSplitGroups() {
	groups := a.panels.splitGroups
	if len(groups) == 0 {
		return
	}
	alive := make(map[string]bool, len(a.panes.Groups))
	collect := func(nodes []*panes.Node) {
		for _, node := range nodes {
			targets := node.Targets()
			members := make([]string, 0, len(targets))
			for _, target := range targets {
				members = append(members, ownerKey(target))
			}
			alive[splitPanelGroupKey(members)] = true
		}
	}
	collect(a.panes.Groups)
	if saved := a.panes.Saved(); !slices.Equal(saved, a.panes.Groups) {
		collect(saved)
	}
	for key := range groups {
		if !alive[key] {
			delete(groups, key)
		}
	}
}

func splitMembersOverlap(a, b []string) bool {
	for _, m := range a {
		if slices.Contains(b, m) {
			return true
		}
	}
	return false
}

// Workspace panels retain the module kind in their owner key. This also
// preserves the keys of previously saved terminal layouts.
func panePanelKey(t panes.Target) string { return string(t.Kind) + "-pane/" + t.ID }

func panePanelTarget(key string) (panes.Target, bool) {
	kind, id, ok := strings.Cut(key, "-pane/")
	return panes.Target{Kind: panes.Kind(kind), ID: id}, ok
}

func (a *App) panelOwner() string {
	if a.hasModulePagePanel() {
		return a.modulePanelKey()
	}
	if t := a.panes.Active; a.HasWorkspacePane(t.Kind) {
		return panePanelKey(t)
	}
	return a.Sidebar.Selected
}

func (a *App) panelMounted() bool {
	if a.Page == ConversationPage && a.panels.splitMounted {
		return slices.Contains(a.panels.splitMembers, a.panelOwner())
	}
	return a.panelOwner() == a.panels.mounted
}

// PanelOwner returns the active right-panel owner key for the current page or pane.
func (a *App) PanelOwner() string { return a.panelOwner() }

// PanelTabOwner resolves an existing tab independently of split focus.
// New tabs still use PanelOwner or an explicitly captured host.
func (a *App) PanelTabOwner(tab panel.Tab) string {
	if a.Page == ConversationPage && a.panels.splitMounted {
		if owner := a.panels.tabOwners[tab]; owner != "" {
			return owner
		}
	}
	return a.panelOwner()
}

// OpenChildPanelTab opens a subagent tab in the active page's right panel
// without navigating away when the current page owns a native module panel.
func (a *App) OpenChildPanelTab(id, title string) {
	if a.isModulePanelPage() {
		a.mountModulePanel(a.modulePanelKey())
		a.CancelPanelClose(panel.Tab{Kind: panel.Subagent, ID: id})
		a.Panel.ShowChild(id, title)
		a.RevealPanel()
		return
	}
	a.RevealConversationPanel()
	a.Panel.ShowChild(id, title)
}

// PanelHost identifies the page and scope of a shared right panel.
type PanelHost struct {
	page Page
	key  string
}

// CapturePanelHost captures the shown module panel (or an active/split
// workspace pane panel on ConversationPage) if it matches scope.
func (a *App) CapturePanelHost(scope string) PanelHost {
	if scope == "" {
		return PanelHost{}
	}
	if a.isModulePanelPage() {
		key := a.modulePanelKey()
		if key != "page/"+string(a.Page)+"#"+scope {
			return PanelHost{}
		}
		return PanelHost{page: a.Page, key: key}
	}
	if a.Page == ConversationPage {
		if a.panels.splitMounted && slices.Contains(a.panels.splitMembers, scope) {
			return PanelHost{page: ConversationPage, key: scope}
		}
		if a.panelOwner() == scope {
			return PanelHost{page: ConversationPage, key: scope}
		}
	}
	return PanelHost{}
}

// IsModulePanelPage reports whether the active page hosts a native module right panel.
func (a *App) IsModulePanelPage() bool {
	return a.isModulePanelPage()
}

// CanHostModulePanel reports whether the active page can display a dynamic
// module-owned tab in the window's right panel. Pages with a custom
// WorkspaceSlots.Details column, HostPage, Settings extension details, or
// paged plugin views return false.
func (a *App) CanHostModulePanel() bool {
	if a.extensionDetails() || a.workspaceDetails() || a.paged() != "" {
		return false
	}
	return a.Page == ConversationPage || a.isModulePanelPage()
}

// CaptureActiveModulePanelHost captures the active native module page's right panel host.
func (a *App) CaptureActiveModulePanelHost() PanelHost {
	if !a.isModulePanelPage() {
		return PanelHost{}
	}
	return PanelHost{page: a.Page, key: a.modulePanelKey()}
}

// SetModulePanelProject associates a panel.Project with a native module panel host
// so embedded project sessions can render Files/Changes tabs in the right panel.
func (a *App) SetModulePanelProject(host PanelHost, pr *panel.Project) {
	if host.key == "" {
		return
	}
	if a.panels.moduleProjects == nil {
		a.panels.moduleProjects = map[string]*panel.Project{}
	}
	a.panels.moduleProjects[host.key] = pr
	if a.panels.mounted == host.key {
		a.Panel.BindProject(pr)
	}
}

func (a *App) modulePanelProject() *panel.Project {
	if !a.isModulePanelPage() || a.panels.moduleProjects == nil {
		return nil
	}
	return a.panels.moduleProjects[a.modulePanelKey()]
}

func (a *App) ShowsPanelHost(host PanelHost) bool {
	if host.key == "" || a.Page != host.page {
		return false
	}
	if host.page == ConversationPage {
		if a.panels.splitMounted && slices.Contains(a.panels.splitMembers, host.key) {
			return true
		}
		return a.panelOwner() == host.key
	}
	return a.isModulePanelPage() && a.modulePanelKey() == host.key
}

// A group can be rebuilt with its panes in another order. Store the true
// owner even when a strip key did not need a suffix at the time of saving.
func (p *conversationPanels) savedSplitTab(tab panel.Tab) panel.Tab {
	tab.Owner = p.tabOwners[tab]
	return tab
}

func restoredSplitTab(owners map[panel.Tab]string, tab panel.Tab) panel.Tab {
	return splitTab(owners, tab.Owner, tab.Unscoped())
}

// splitTab keeps the first path compatible with existing panel callers.
// A second owner receives a distinct strip key, never a modified file path.
func splitTab(owners map[panel.Tab]string, owner string, tab panel.Tab) panel.Tab {
	switch tab.Kind {
	case panel.Files, panel.Changes, panel.Documents, panel.History:
		scoped := tab
		scoped.Owner = owner
		if owners[scoped] != "" || owners[tab] != "" && owners[tab] != owner {
			return scoped
		}
	}
	return tab
}

func (a *App) splitTabProject(tab panel.Tab) *panel.Project {
	p := &a.panels
	owner := p.tabOwners[tab]
	if owner == "" {
		owner = tab.Owner
	}
	if owner == "" {
		owner = p.openingOwner
	}
	if owner == "" {
		owner = p.splitActiveOwner
	}
	if pr := p.moduleProjects[owner]; pr != nil {
		return pr
	}
	if kept := p.parked[owner]; kept != nil {
		return kept.project
	}
	return nil
}

// PanelHostOwnsTab checks that the shown tab actually belongs to the captured host.
func (a *App) PanelHostOwnsTab(host PanelHost, tab panel.Tab) bool {
	if a.panels.splitMounted && host.page == ConversationPage {
		tab = splitTab(a.panels.tabOwners, host.key, tab)
	}
	if !a.ShowsPanelHost(host) || !slices.Contains(a.Panel.Tabs, tab) {
		return false
	}
	if a.panels.splitMounted && host.page == ConversationPage {
		return a.panels.tabOwners[tab] == host.key || slices.Contains(a.panels.tabSharedOwners[tab], host.key)
	}
	return a.panels.mounted == host.key
}

// DropScopedPanelTab releases a transcript resource when its host goes away.
// Changes use relative paths, so a global removal could also close the same
// file in another workspace. Browser and preview IDs are generation-specific.
func (a *App) DropScopedPanelTab(host PanelHost, tab panel.Tab) {
	if tab.Kind != panel.Changes {
		a.TakePanelTab(tab)
		a.DropPanelTab(tab)
		return
	}
	if host.key == "" || !slices.Contains(a.ConversationTabs(host.key), tab) {
		return
	}
	p := &a.panels
	if p.splitMounted && slices.Contains(p.splitMembers, host.key) {
		key := splitTab(p.tabOwners, host.key, tab)
		if p.tabOwners[key] == host.key {
			a.Panel.Close(key)
			a.syncSplitPanelTabs("")
		}
		return
	}
	if p.mounted == host.key {
		a.Panel.Close(tab)
		return
	}
	if kept := p.parked[host.key]; kept != nil {
		kept.Tabs, kept.History, kept.Active = panel.ClosedWithHistory(kept.Tabs, kept.History, tab, kept.Active)
		if len(kept.Tabs) == 0 {
			kept.Open = false
		}
		if !a.HasPanelTab(tab) {
			a.Panel.DiscardTabChrome(tab)
		}
	}
}

// OpenScopedPanel adds a shared resource to the captured host without navigating.
func (a *App) OpenScopedPanel(host PanelHost, show func(*panel.State)) bool {
	if !a.ShowsPanelHost(host) {
		return false
	}
	if host.page == ConversationPage {
		a.MountPanel()
		if a.panels.splitMounted {
			a.showSplitPanel(host.key, show)
		} else {
			show(a.Panel)
		}
		a.RevealPanel()
		return true
	}
	a.mountModulePanel(host.key)
	show(a.Panel)
	a.RevealPanel()
	return true
}

// A new path has no entry in tabOwners until the callback completes. Resolve
// both the tab and its project against the captured host during that gap.
func (a *App) showSplitPanel(owner string, show func(*panel.State)) {
	previous, resolve := a.panels.openingOwner, a.Panel.ResolveTab
	defer func() { a.panels.openingOwner, a.Panel.ResolveTab = previous, resolve }()
	a.panels.openingOwner = owner
	a.Panel.ResolveTab = func(tab panel.Tab) panel.Tab {
		return splitTab(a.panels.tabOwners, owner, tab)
	}
	show(a.Panel)
	a.syncSplitPanelTabs(owner)
}

func (a *App) openRelatedTab(tab panel.Tab) {
	a.showSplitPanel(a.activePanelTabOwner(), func(s *panel.State) { s.Show(tab) })
}

// ShowConversationTab opens a workspace item in the specified conversation
// even when the active tab in the merged strip belongs to another pane.
func (a *App) ShowConversationTab(id string, tab panel.Tab) {
	a.RevealConversationPanel()
	if a.panels.splitMounted && slices.Contains(a.panels.splitMembers, id) {
		a.showSplitPanel(id, func(s *panel.State) { s.Show(tab) })
		return
	}
	a.Panel.Show(tab)
}

func (a *App) mountModulePanel(key string) {
	if a.panels.parked[key] == nil && (a.panels.mounted != key || len(a.Panel.Tabs) == 0) {
		a.park(key, &ConversationPanel{})
	}
	a.MountPanel()
}

// RevealPanel opens the right panel on the current page without navigating away
// from native module pages.
func (a *App) RevealPanel() {
	defer a.Notify()
	a.MountPanel()
	a.syncPanel()
	if a.Page == ConversationPage {
		a.Panel.Sync(a.panels.project)
	}
	a.PanelOpen = true
}

// RevealConversationPanel shows the active pane's right panel.
// Explicit open actions call it before changing the mounted panel's tabs.
func (a *App) RevealConversationPanel() {
	if !a.projectsEnabled {
		return
	}
	defer a.Notify()
	a.MountPanel()
	if a.Page != ConversationPage {
		a.Navigate(ConversationPage)
	}
	a.syncPanel()
	a.Panel.Sync(a.panels.project)
	a.PanelOpen = true
}

// syncSplitPanelTabs reconciles live a.Panel.Tabs with per-owner parked panels
// while a split workspace's merged right panel is mounted. Any newly opened
// tab is attributed to attributeOwner (defaulting to the focused pane), and
// any closed tab is removed only from its owning pane.
func (a *App) syncSplitPanelTabs(attributeOwner string) {
	p := &a.panels
	if !p.splitMounted {
		return
	}
	if attributeOwner == "" {
		attributeOwner = p.splitActiveOwner
	}
	if attributeOwner == "" && len(p.splitMembers) > 0 {
		attributeOwner = p.splitMembers[0]
	}
	if p.tabOwners == nil {
		p.tabOwners = map[panel.Tab]string{}
	}
	if p.tabSharedOwners == nil {
		p.tabSharedOwners = map[panel.Tab][]string{}
	}
	for _, tab := range a.Panel.Tabs {
		if _, known := p.tabOwners[tab]; !known && attributeOwner != "" {
			p.tabOwners[tab] = attributeOwner
			if !slices.Contains(p.tabSharedOwners[tab], attributeOwner) {
				p.tabSharedOwners[tab] = append(p.tabSharedOwners[tab], attributeOwner)
			}
			kept := p.parked[attributeOwner]
			if kept == nil {
				kept = &ConversationPanel{}
				a.park(attributeOwner, kept)
			}
			kept.Tabs = panel.Opened(kept.Tabs, tab.Unscoped())
			kept.Active = tab.Unscoped()
			kept.Open = true
		}
	}
	for tab, primaryOwner := range p.tabOwners {
		if !slices.Contains(a.Panel.Tabs, tab) {
			if kept := p.parked[primaryOwner]; kept != nil {
				kept.Tabs, kept.History, kept.Active = panel.ClosedWithHistory(kept.Tabs, kept.History, tab.Unscoped(), kept.Active)
				if len(kept.Tabs) == 0 {
					kept.Open = false
				}
			}
			delete(p.tabOwners, tab)
			delete(p.tabSharedOwners, tab)
		}
	}
	if a.Panel.Active != (panel.Tab{}) {
		if owner := p.tabOwners[a.Panel.Active]; owner != "" {
			if kept := p.parked[owner]; kept != nil && slices.Contains(kept.Tabs, a.Panel.Active.Unscoped()) {
				kept.Active = a.Panel.Active.Unscoped()
			}
		}
	}
	if p.splitGroupKey != "" {
		if p.splitGroups == nil {
			p.splitGroups = map[string]*splitGroupPanel{}
		}
		grp := p.splitGroups[p.splitGroupKey]
		if grp == nil {
			grp = &splitGroupPanel{}
			p.splitGroups[p.splitGroupKey] = grp
		}
		grp.Open = a.PanelOpen
		grp.Active = p.savedSplitTab(a.Panel.Active)
		grp.History = a.Panel.History()
		for i, tab := range grp.History {
			grp.History[i] = p.savedSplitTab(tab)
		}
		if a.panelWidthCustomized() {
			grp.Width = a.PanelWidth
		}
	}
}

func (a *App) activePanelTabOwner() string {
	p := &a.panels
	if p.splitMounted && a.Page == ConversationPage {
		if a.Panel.Active != (panel.Tab{}) {
			if owner := p.tabOwners[a.Panel.Active]; owner != "" {
				return owner
			}
		}
		if p.splitActiveOwner != "" {
			return p.splitActiveOwner
		}
	}
	return a.panelOwner()
}

// PanelTarget returns the workspace target that owns the active right-panel
// tab when a split's merged panel is mounted, or the active pane otherwise.
func (a *App) PanelTarget() panes.Target {
	// Before the next mount the cached split owner still attributes pending
	// tabs to the previous pane. An empty panel follows selection immediately.
	if a.Page == ConversationPage && a.panels.splitMounted && a.Panel.Active != (panel.Tab{}) {
		owner := a.activePanelTabOwner()
		if t, ok := a.targetForOwner(owner); ok {
			return t
		}
	}
	if t := a.panes.Active; t.Kind != "" && t.Kind != panes.Session {
		return t
	}
	return panes.Target{Kind: panes.Session, ID: a.Sidebar.Selected}
}

func (a *App) targetForOwner(owner string) (panes.Target, bool) {
	if owner == "" {
		return panes.Target{}, false
	}
	if g := a.panes.Displayed(); g != nil {
		for _, t := range g.Targets() {
			if ownerKey(t) == owner {
				return t, true
			}
		}
	}
	if t, ok := panePanelTarget(owner); ok {
		return t, true
	}
	return panes.Target{Kind: panes.Session, ID: owner}, true
}

func (a *App) splitTabOwner(c *ui.Context, t panel.Tab) (string, bool) {
	p := &a.panels
	if !p.splitMounted {
		return "", false
	}
	owner := p.tabOwners[t]
	if owner == "" {
		return "", false
	}
	target, ok := a.targetForOwner(owner)
	if !ok {
		return "", false
	}
	return a.paneTitle(c, target), owner == p.splitActiveOwner
}

// MountPanel gives the panel to the active pane (or merges all members' panels
// into one shared right panel while a split workspace is displayed). Each pane
// retains its own underlying tabs in parked[owner] so leaving or dissolving a
// split cleanly restores each pane's own tabs without cross-contamination.
func (a *App) MountPanel() {
	p := &a.panels
	if a.Panel.OnEmpty == nil {
		a.Panel.OnEmpty = a.foldConversationPanel
		a.Panel.SharedItem = a.sharedPanelItem
		a.Panel.OnCloseConfirmed = a.notePanelClose
	}
	if a.Page == ConversationPage {
		if displayed := a.panes.Displayed(); displayed != nil {
			targets := displayed.Targets()
			members := make([]string, 0, len(targets))
			for _, t := range targets {
				if k := ownerKey(t); k != "" {
					members = append(members, k)
				}
			}
			activeOwner := ownerKey(a.panes.Active)
			if activeOwner == "" && len(members) > 0 {
				activeOwner = members[0]
			}

			// Same split group: keep the merged panel open and stable; sync any
			// tabs opened on the previous active pane first, then shift focus.
			if p.splitMounted && slices.Equal(p.splitMembers, members) {
				a.syncSplitPanelTabs(p.splitActiveOwner)
				p.splitActiveOwner = activeOwner
				for tab, owners := range p.tabSharedOwners {
					if slices.Contains(owners, activeOwner) {
						p.tabOwners[tab] = activeOwner
					}
				}
				return
			}

			// Entering a split or changing split membership: flush previous state.
			var prevGrp *splitGroupPanel
			var prevMembers []string
			if p.splitMounted {
				a.syncSplitPanelTabs(p.splitActiveOwner)
				prevGrp = p.splitGroups[p.splitGroupKey]
				prevMembers = p.splitMembers
			} else if p.mounted != "" {
				if len(a.Panel.Tabs) > 0 || a.PanelOpen {
					savedW := float32(0)
					if a.panelWidthCustomized() {
						savedW = a.PanelWidth
					}
					a.park(p.mounted, &ConversationPanel{
						Tabs:    slices.Clone(a.Panel.Tabs),
						Active:  a.Panel.Active,
						History: a.Panel.History(),
						Open:    a.PanelOpen,
						Width:   savedW,
						project: p.project,
					})
				}
				p.mounted = ""
			} else if len(a.Panel.Tabs) > 0 || a.PanelOpen {
				// Unmounted initial tabs join the active owner before merging.
				savedW := float32(0)
				if a.panelWidthCustomized() {
					savedW = a.PanelWidth
				}
				kept := p.parked[activeOwner]
				if kept == nil {
					kept = &ConversationPanel{}
					a.park(activeOwner, kept)
				}
				for _, t := range a.Panel.Tabs {
					kept.Tabs = panel.Opened(kept.Tabs, t)
				}
				if a.Panel.Active != (panel.Tab{}) {
					kept.Active = a.Panel.Active
				}
				kept.Open = kept.Open || a.PanelOpen
				if savedW > 0 {
					kept.Width = savedW
				}
			}

			// Build merged tab strip from each member's parked panel.
			mergedTabs := make([]panel.Tab, 0)
			tabOwners := make(map[panel.Tab]string)
			tabShared := make(map[panel.Tab][]string)
			anyMemberOpen := false
			var fallbackWidth float32
			var focusedActive, firstOpenActive panel.Tab
			for _, m := range members {
				kept := p.parked[m]
				if kept == nil {
					continue
				}
				if kept.Open && len(kept.Tabs) > 0 {
					anyMemberOpen = true
				}
				if m == activeOwner && kept.Width > 0 {
					fallbackWidth = kept.Width
				} else if fallbackWidth == 0 && kept.Width > 0 {
					fallbackWidth = kept.Width
				}
				for _, tab := range kept.Tabs {
					tab = splitTab(tabOwners, m, tab)
					if kept.Active == tab.Unscoped() {
						if m == activeOwner {
							focusedActive = tab
						}
						if kept.Open && firstOpenActive == (panel.Tab{}) {
							firstOpenActive = tab
						}
					}
					if !slices.Contains(tabShared[tab], m) {
						tabShared[tab] = append(tabShared[tab], m)
					}
					if _, exists := tabOwners[tab]; !exists {
						mergedTabs = append(mergedTabs, tab)
						tabOwners[tab] = m
					} else if m == activeOwner {
						tabOwners[tab] = m
					}
				}
			}

			if p.splitGroups == nil {
				p.splitGroups = map[string]*splitGroupPanel{}
			}
			a.pruneSplitGroups()
			nextGroupKey := splitPanelGroupKey(members)
			grp := p.splitGroups[nextGroupKey]
			if grp == nil {
				grp = &splitGroupPanel{Open: anyMemberOpen, Width: fallbackWidth}
				if prevGrp != nil && splitMembersOverlap(prevMembers, members) {
					grp.Open = prevGrp.Open || anyMemberOpen
					if prevGrp.Width > 0 {
						grp.Width = prevGrp.Width
					}
					grp.Active = prevGrp.Active
					grp.History = slices.Clone(prevGrp.History)
				}
				p.splitGroups[nextGroupKey] = grp
			}
			activeTab := restoredSplitTab(tabOwners, grp.Active)
			if activeTab == (panel.Tab{}) || !slices.Contains(mergedTabs, activeTab) {
				switch {
				case focusedActive != (panel.Tab{}) && slices.Contains(mergedTabs, focusedActive):
					activeTab = focusedActive
				case firstOpenActive != (panel.Tab{}) && slices.Contains(mergedTabs, firstOpenActive):
					activeTab = firstOpenActive
				case len(mergedTabs) > 0:
					activeTab = mergedTabs[len(mergedTabs)-1]
				default:
					activeTab = panel.Tab{}
				}
			}
			open := grp.Open && len(mergedTabs) > 0
			grp.Open = open

			history := slices.Clone(grp.History)
			for i, tab := range history {
				history[i] = restoredSplitTab(tabOwners, tab)
			}
			a.Panel.MountWithHistory(mergedTabs, activeTab, history)
			a.PanelOpen = open
			if grp.Width > 0 {
				a.PanelWidth = max(grp.Width, PanelMin)
				a.panelResized = true
			} else {
				a.PanelWidth = 0
				a.panelAutoWidth = 0
				a.panelResized = false
			}
			p.splitMounted = true
			p.splitGroupKey = nextGroupKey
			p.splitMembers = members
			p.splitActiveOwner = activeOwner
			p.tabOwners = tabOwners
			p.tabSharedOwners = tabShared
			a.Panel.TabProject = a.splitTabProject
			a.Panel.OpenRelated = a.openRelatedTab
			p.mounted = ""
			p.project = nil
			p.focusMain = false
			return
		}
	}

	// Leaving split mode back to standalone: flush per-owner panels first.
	if p.splitMounted {
		a.syncSplitPanelTabs(p.splitActiveOwner)
		a.pruneSplitGroups()
		a.Panel.Mount(nil, panel.Tab{})
		a.Panel.TabProject = nil
		a.Panel.OpenRelated = nil
		p.splitMounted = false
		p.splitGroupKey = ""
		p.splitMembers = nil
		p.splitActiveOwner = ""
		p.tabOwners = nil
		p.tabSharedOwners = nil
		p.mounted = ""
		a.PanelOpen = false
		a.PanelWidth = 0
		a.panelAutoWidth = 0
		a.panelResized = false
	}

	selected := a.panelOwner()
	if selected != p.mounted {
		kept := p.parked[selected]
		delete(p.parked, selected)
		if p.mounted == "" {
			// Nothing was mounted: what is open joins the conversation's own.
			if kept != nil {
				tabs, active := kept.Tabs, a.Panel.Active
				for _, t := range a.Panel.Tabs {
					tabs = panel.Opened(tabs, t)
				}
				if active == (panel.Tab{}) {
					active = kept.Active
				}
				a.Panel.Mount(tabs, active)
				a.PanelOpen = a.PanelOpen || kept.Open
				if kept.Width > 0 {
					a.PanelWidth = max(kept.Width, PanelMin)
					a.panelResized = true
				}
			}
		} else {
			if len(a.Panel.Tabs) > 0 || a.PanelOpen {
				savedW := float32(0)
				if a.panelWidthCustomized() {
					savedW = a.PanelWidth
				}
				a.park(p.mounted, &ConversationPanel{Tabs: slices.Clone(a.Panel.Tabs), Active: a.Panel.Active, History: a.Panel.History(), Open: a.PanelOpen, Width: savedW, project: p.project})
			}
			if kept == nil {
				kept = &ConversationPanel{}
			}
			a.Panel.MountWithHistory(kept.Tabs, kept.Active, kept.History)
			a.PanelOpen = kept.Open
			if kept.Width > 0 {
				a.PanelWidth = max(kept.Width, PanelMin)
				a.panelResized = true
			} else {
				a.PanelWidth = 0
				a.panelAutoWidth = 0
				a.panelResized = false
			}
		}
		p.mounted, p.project, p.focusMain = selected, nil, false
	}
	for id, other := range p.parked {
		other.Tabs = slices.DeleteFunc(other.Tabs, func(t panel.Tab) bool {
			return t.Kind == panel.Terminal && slices.Contains(a.Panel.Tabs, t)
		})
		if len(other.Tabs) == 0 && !other.Open {
			delete(p.parked, id)
		}
	}
}

func (a *App) foldConversationPanel() {
	if a.PanelOpen {
		a.PanelOpen = false
		a.panels.focusMain = true
		a.Notify()
	}
}

func (a *App) sharedPanelItem(pr *panel.Project, t panel.Tab) bool {
	primary := ""
	if a.panels.splitMounted {
		primary = a.panels.tabOwners[t]
	}
	for id, kept := range a.panels.parked {
		if a.panels.splitMounted && id == primary {
			continue
		}
		if (kept.project == nil || kept.project == pr) && slices.Contains(kept.Tabs, t.Unscoped()) {
			return true
		}
	}
	return false
}

func (a *App) park(id string, kept *ConversationPanel) {
	if a.panels.parked == nil {
		a.panels.parked = map[string]*ConversationPanel{}
	}
	a.panels.parked[id] = kept
}

// renamePanel gives a draft's panel to the session it became, as the
// reference's State.promote.
func (a *App) renamePanel(before, after string) {
	p := &a.panels
	if p.mounted == before {
		p.mounted = after
	}
	for tab, owner := range p.pendingCloses {
		if owner == before {
			p.pendingCloses[tab] = after
		}
	}
	if kept := p.parked[before]; kept != nil {
		delete(p.parked, before)
		if p.parked[after] == nil && p.mounted != after {
			p.parked[after] = kept
		}
	}
}

// PanelConversations are the conversations that have a panel: the shown one
// first, then the others in order. A main terminal pane's panel is not a
// conversation's: it leaves with its pane (DropWorkspaceTerminal).
func (a *App) PanelConversations() []string {
	var ids []string
	for id := range a.panels.parked {
		if _, pane := panePanelTarget(id); !pane {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if _, pane := panePanelTarget(a.panels.mounted); a.panels.mounted != "" && !pane {
		ids = append([]string{a.panels.mounted}, ids...)
	}
	return ids
}

// ConversationTabs are a conversation's panel tabs, shown or not.
func (a *App) ConversationTabs(id string) []panel.Tab {
	if a.panels.splitMounted {
		a.syncSplitPanelTabs("")
		if kept := a.panels.parked[id]; kept != nil {
			return kept.Tabs
		}
		return nil
	}
	if id == a.panels.mounted {
		return a.Panel.Tabs
	}
	if kept := a.panels.parked[id]; kept != nil {
		return kept.Tabs
	}
	return nil
}

// ConversationActiveTab is the tab a conversation's panel shows, on screen or
// not.
func (a *App) ConversationActiveTab(id string) panel.Tab {
	if a.panels.splitMounted {
		a.syncSplitPanelTabs("")
		if kept := a.panels.parked[id]; kept != nil {
			return kept.Active
		}
		return panel.Tab{}
	}
	if id == a.panels.mounted {
		return a.Panel.Active
	}
	if kept := a.panels.parked[id]; kept != nil {
		return kept.Active
	}
	return panel.Tab{}
}

// AllPanelTabs are the panel tabs of every pane, the shown one's first.
func (a *App) AllPanelTabs() []panel.Tab {
	tabs := slices.Clone(a.Panel.Tabs)
	ids := make([]string, 0, len(a.panels.parked))
	for id := range a.panels.parked {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		tabs = append(tabs, a.panels.parked[id].Tabs...)
	}
	return tabs
}

// HasPanelTab reports whether any conversation's panel has t.
func (a *App) HasPanelTab(t panel.Tab) bool {
	if slices.Contains(a.Panel.Tabs, t) {
		return true
	}
	for _, kept := range a.panels.parked {
		if slices.Contains(kept.Tabs, t) {
			return true
		}
	}
	return false
}

func (a *App) notePanelClose(t panel.Tab) {
	if a.panels.pendingCloses == nil {
		a.panels.pendingCloses = map[panel.Tab]string{}
	}
	owner := a.panels.mounted
	if a.panels.splitMounted {
		if o := a.panels.tabOwners[t]; o != "" {
			owner = o
		} else {
			owner = a.panels.splitActiveOwner
		}
	}
	a.panels.pendingCloses[t] = owner
}

// CancelPanelClose clears a failed close so a later removal stays passive.
func (a *App) CancelPanelClose(t panel.Tab) { delete(a.panels.pendingCloses, t) }

// CancelTerminalClose clears a failed close so a later shell exit stays passive.
func (a *App) CancelTerminalClose(id string) {
	a.CancelPanelClose(panel.Tab{Kind: panel.Terminal, ID: id})
}

// DropPanelTab removes a tab from the window, shown or not, then releases it.
// Acknowledging an explicit asynchronous close can also fold its panel.
func (a *App) DropPanelTab(t panel.Tab) {
	if owner, confirmed := a.panels.pendingCloses[t]; confirmed {
		a.CancelPanelClose(t)
		a.foldPanelOf(owner, t)
	}
	a.dropPanelTab(t)
	a.Panel.DiscardTabChrome(t)
}

// TakePanelTab takes t out of the panel that has it, shown or not, to show
// it in the main workspace. A panel it was the only tab of closes, as on an
// explicit close, rather than staying open with nothing in it.
func (a *App) TakePanelTab(t panel.Tab) {
	if slices.Contains(a.Panel.Tabs, t) {
		a.foldPanelOf(a.panels.mounted, t)
	}
	for id, kept := range a.panels.parked {
		if slices.Contains(kept.Tabs, t) {
			a.foldPanelOf(id, t)
		}
	}
	a.CancelPanelClose(t)
	a.dropPanelTab(t)
}

// foldPanelOf closes owner's panel when t is its only tab.
func (a *App) foldPanelOf(owner string, t panel.Tab) {
	if a.panels.splitMounted {
		if len(a.Panel.Tabs) == 1 && a.Panel.Tabs[0] == t {
			a.foldConversationPanel()
		}
		if kept := a.panels.parked[owner]; kept != nil && len(kept.Tabs) == 1 && kept.Tabs[0] == t {
			kept.Open = false
		}
		return
	}
	if tabs := a.ConversationTabs(owner); len(tabs) != 1 || tabs[0] != t {
		return
	}
	if owner == a.panels.mounted {
		a.foldConversationPanel()
	} else if kept := a.panels.parked[owner]; kept != nil {
		kept.Open = false
	}
}

func (a *App) dropPanelTab(t panel.Tab) {
	if slices.Contains(a.Panel.Tabs, t) {
		a.Panel.DropTab(t)
	}
	delete(a.panels.tabOwners, t)
	delete(a.panels.tabSharedOwners, t)
	for _, kept := range a.panels.parked {
		if slices.Contains(kept.Tabs, t) {
			kept.Tabs, kept.History, kept.Active = panel.ClosedWithHistory(kept.Tabs, kept.History, t, kept.Active)
		}
	}
}

// MovePanelTab gives t to conversation id's panel, behind its shown tab: a
// tab opened for a conversation that is not on screen, as the page its agent
// opened.
func (a *App) MovePanelTab(t panel.Tab, id string) {
	if id == "" || slices.Contains(a.ConversationTabs(id), t) {
		return
	}
	a.dropPanelTab(t)
	if id == a.panels.mounted {
		a.Panel.Tabs = panel.Opened(a.Panel.Tabs, t)
		return
	}
	kept := a.panels.parked[id]
	if kept == nil {
		kept = &ConversationPanel{}
		a.park(id, kept)
	}
	kept.Tabs = panel.Opened(kept.Tabs, t)
	if kept.Active == (panel.Tab{}) {
		kept.Active = t
	}
}

// OpenModulePanelTab opens or activates a dynamic module-owned tab in the
// active owner's right panel, stealing it from any parked owner first so a
// single module tab key never lives in two strips simultaneously.
func (a *App) OpenModulePanelTab(t panel.Tab, mt panel.ModuleTab) {
	if a.isModulePanelPage() {
		a.mountModulePanel(a.modulePanelKey())
	} else {
		a.MountPanel()
	}
	for id, kept := range a.panels.parked {
		if slices.Contains(kept.Tabs, t) {
			a.foldPanelOf(id, t)
			kept.Tabs, kept.Active = panel.Closed(kept.Tabs, t, kept.Active)
			if len(kept.Tabs) == 0 && !kept.Open {
				delete(a.panels.parked, id)
			}
		}
	}
	a.CancelPanelClose(t)
	// The tab goes in before the reveal: a module page owns the panel only
	// while it holds tabs, so an empty one would hand it back to the
	// conversation the reveal mounts.
	a.Panel.OpenModuleTab(t, mt)
	if a.panels.splitMounted {
		a.syncSplitPanelTabs(a.panels.splitActiveOwner)
	}
	a.RevealPanel()
}

// CloseModulePanelTab removes a dynamic module-owned tab across both the
// active and parked panels, folding any owner whose sole tab it was and
// releasing its registered closure.
func (a *App) CloseModulePanelTab(t panel.Tab) bool {
	if !a.Panel.IsModuleTab(t) && !a.HasPanelTab(t) {
		return false
	}
	if slices.Contains(a.Panel.Tabs, t) {
		a.foldPanelOf(a.panels.mounted, t)
	}
	for id, kept := range a.panels.parked {
		if slices.Contains(kept.Tabs, t) {
			a.foldPanelOf(id, t)
		}
	}
	a.CancelPanelClose(t)
	a.dropPanelTab(t)
	for id, kept := range a.panels.parked {
		if len(kept.Tabs) == 0 && !kept.Open {
			delete(a.panels.parked, id)
		}
	}
	a.Panel.DiscardTabChrome(t)
	return true
}

// DropPanel forgets a conversation's panel, as when the conversation is
// deleted or archived. The owner of what its tabs show closes that first.
func (a *App) DropPanel(id string) {
	if a.panels.splitMounted {
		a.syncSplitPanelTabs("")
	}
	tabs := slices.Clone(a.ConversationTabs(id))
	delete(a.panels.parked, id)
	if a.panels.splitMounted {
		for _, tab := range tabs {
			tab = splitTab(a.panels.tabOwners, id, tab)
			owners := slices.DeleteFunc(slices.Clone(a.panels.tabSharedOwners[tab]), func(o string) bool { return o == id })
			if len(owners) == 0 {
				delete(a.panels.tabSharedOwners, tab)
				if a.panels.tabOwners[tab] == id {
					delete(a.panels.tabOwners, tab)
					a.Panel.DropTab(tab)
				}
			} else {
				a.panels.tabSharedOwners[tab] = owners
				if a.panels.tabOwners[tab] == id {
					a.panels.tabOwners[tab] = owners[0]
				}
			}
		}
	} else if id == a.panels.mounted {
		a.Panel.Mount(nil, panel.Tab{})
	}
	for _, tab := range tabs {
		if !a.HasPanelTab(tab) {
			a.Panel.DetachTab(tab)
		}
	}
}

// dropPanePanel forgets main terminal pane id's panel with its surface.
// The processes of its terminal tabs stay in their Node's inventory.
func (a *App) dropPanePanel(t panes.Target) {
	owner := panePanelKey(t)
	a.DropPanel(owner)
	if owner == a.panels.mounted {
		a.PanelOpen = false
	}
}

// savedPanels are the panels that come back after a relaunch: every
// conversation's but the shown one's, which the window state's own fields
// keep. A live window's unsent chats are not kept: their IDs do not outlive
// the window.
func (a *App) savedPanels() map[string]ConversationPanel {
	if a.panels.splitMounted {
		a.syncSplitPanelTabs("")
	}
	var saved map[string]ConversationPanel
	for id, kept := range a.panels.parked {
		if !a.keepsPanel(id) {
			continue
		}
		tabs := a.keptTabs(kept.Tabs)
		if len(tabs) == 0 && !kept.Open {
			continue
		}
		if saved == nil {
			saved = map[string]ConversationPanel{}
		}
		saved[id] = ConversationPanel{Tabs: tabs, Active: savedPanelTab(tabs, kept.Active), Open: kept.Open, Width: kept.Width}
	}
	return saved
}

// keepsPanel reports whether a conversation's panel is saved.
func (a *App) keepsPanel(id string) bool {
	if strings.HasPrefix(id, "page/") {
		return false
	}
	if t, ok := panePanelTarget(id); ok {
		return a.paneExists(t)
	}
	return id != "" && (a.Preview || !strings.HasPrefix(id, "draft/"))
}

// restorePanels takes the saved panels at start-up. The tabs of the
// conversation the file names wait for it; a file from before panels belonged
// to conversations names none, and the first conversation shown takes its
// tabs.
func (a *App) restorePanels(p Prefs) {
	var width float32
	if p.PanelWidth > 0 {
		width = max(p.PanelWidth, PanelMin)
	}
	if a.panels.mounted != "" || len(a.Panel.Tabs) != 0 || len(a.panels.parked) != 0 {
		// A reload can hide a live panel, but saved tabs cannot replace or
		// resurrect its in-memory tabs.
		a.MountPanel()
		if p.PanelOf == "" || p.PanelOf == a.panels.mounted {
			a.PanelWidth, a.PanelOpen = width, p.PanelOpen
			a.panelResized = width > 0
			a.panelAutoWidth = 0
		} else if kept := a.panels.parked[p.PanelOf]; kept != nil {
			kept.Width, kept.Open = width, p.PanelOpen
		}
		return
	}
	a.PanelWidth, a.PanelOpen = width, p.PanelOpen
	a.panelResized = width > 0
	a.panelAutoWidth = 0
	tabs := a.keptTabs(p.PanelTabs)
	if len(p.PanelTabs) == 0 && a.keeps(p.PanelTab) {
		tabs = []panel.Tab{p.PanelTab}
	}
	active := savedPanelTab(tabs, p.PanelTab)
	if p.PanelOf != "" && p.PanelOf != a.Sidebar.Selected {
		if len(tabs) > 0 || p.PanelOpen {
			a.park(p.PanelOf, &ConversationPanel{Tabs: tabs, Active: active, Open: p.PanelOpen, Width: width})
		}
		a.PanelOpen = false
	} else {
		a.Panel.Mount(tabs, active)
		a.panels.mounted = p.PanelOf
	}
	for id, saved := range p.Panels {
		kept := saved
		kept.Tabs = a.keptTabs(saved.Tabs)
		kept.Active = savedPanelTab(kept.Tabs, kept.Active)
		if id == p.PanelOf || len(kept.Tabs) == 0 && !kept.Open {
			continue
		}
		a.park(id, &kept)
		a.Panel.Reserve(kept.Tabs...)
	}
	a.Panel.Reserve(tabs...)
}
