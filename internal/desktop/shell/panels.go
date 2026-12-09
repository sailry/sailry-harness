package shell

import (
	"slices"
	"strings"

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

// PanelOwner returns the active right-panel owner key for the current page or pane.
func (a *App) PanelOwner() string { return a.panelOwner() }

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

// CapturePanelHost captures the shown module panel if it matches scope.
func (a *App) CapturePanelHost(scope string) PanelHost {
	if scope == "" || !a.isModulePanelPage() {
		return PanelHost{}
	}
	key := a.modulePanelKey()
	if key != "page/"+string(a.Page)+"#"+scope {
		return PanelHost{}
	}
	return PanelHost{page: a.Page, key: key}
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
	return host.key != "" && a.Page == host.page && a.isModulePanelPage() && a.modulePanelKey() == host.key
}

// PanelHostOwnsTab checks that the shown tab actually belongs to the captured host.
func (a *App) PanelHostOwnsTab(host PanelHost, tab panel.Tab) bool {
	return a.ShowsPanelHost(host) && a.panels.mounted == host.key && slices.Contains(a.Panel.Tabs, tab)
}

// OpenScopedPanel adds a shared resource to the captured host without navigating.
func (a *App) OpenScopedPanel(host PanelHost, show func(*panel.State)) bool {
	if !a.ShowsPanelHost(host) {
		return false
	}
	a.mountModulePanel(host.key)
	show(a.Panel)
	a.RevealPanel()
	return true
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
	a.MountPanel()
	if a.Page != ConversationPage {
		a.Navigate(ConversationPage)
	}
	a.syncPanel()
	a.Panel.Sync(a.panels.project)
	a.PanelOpen = true
}

// MountPanel gives the panel to the active pane: the tabs of the one left are
// kept for its return, and the active one's come back, or the closed panel of
// a pane that never opened it. The first pane takes what the window opened
// before it. A terminal has one tab in the window: the one in the shown panel.
func (a *App) MountPanel() {
	p := &a.panels
	if a.Panel.OnEmpty == nil {
		a.Panel.OnEmpty = a.foldConversationPanel
		a.Panel.SharedItem = a.sharedPanelItem
		a.Panel.OnCloseConfirmed = a.notePanelClose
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
	}
}

func (a *App) sharedPanelItem(pr *panel.Project, t panel.Tab) bool {
	for _, kept := range a.panels.parked {
		if (kept.project == nil || kept.project == pr) && slices.Contains(kept.Tabs, t) {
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
	a.panels.pendingCloses[t] = a.panels.mounted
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
	if tabs := a.ConversationTabs(owner); len(tabs) != 1 || tabs[0] != t {
		return
	}
	if owner == a.panels.mounted {
		a.foldConversationPanel()
	} else {
		a.panels.parked[owner].Open = false
	}
}

func (a *App) dropPanelTab(t panel.Tab) {
	if slices.Contains(a.Panel.Tabs, t) {
		a.Panel.DropTab(t)
	}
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
	tabs := slices.Clone(a.ConversationTabs(id))
	delete(a.panels.parked, id)
	if id == a.panels.mounted {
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
