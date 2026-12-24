// Package panel is the right panel beside the conversation: a row of resource
// tabs (files, changes, checkpoints, documents, browser, terminal) over the
// active one, or the launcher when none is open. The frame owns its width,
// motion and toggle (internal/desktop/shell).
package panel

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// Kind is a resource the panel shows in a tab.
type Kind string

const (
	Files     Kind = "files"
	Changes   Kind = "git"
	History   Kind = "checkpoints"
	Documents Kind = "documents"
	Browser   Kind = "browser"
	Computer  Kind = "computer"
	Terminal  Kind = "terminal"
)

// Resource is a kind's tab: its icon and label, and the shortcut that opens it, if any.
type Resource struct {
	Kind  Kind
	Icon  *ui.SVG
	Label string // i18n key
	Order int
	Mods  ui.Modifiers
	Key   ui.Key
	// Keystroke accepts a single manifest-style chord when Key is not set.
	Keystroke string
	// Available reports whether the resource can be offered in the current state.
	Available func(*State) bool
	// OwnsInset lets the resource lay out its toolbar and scrollable content separately.
	OwnsInset bool
	// HiddenFromMenu omits the resource from the launcher and "+" menu; it opens on demand.
	HiddenFromMenu bool
	// Open overrides the standard open-or-focus action; New opens a fresh instance.
	Open         func(*State)
	New          func(*State)
	Render       func(*ui.Context, *State, Tab)
	Title        func(*State, Tab) string
	Busy         func(*State, Tab) bool
	TabMenu      func(*ui.Context, *ui.Menu, *State, Tab)
	Find         func(*State, Tab) bool
	ConfirmClose func(*State, Tab) CloseConfirmation
	Release      func(*State, Tab, TabRelease)
	// Numbered reserves restored numeric tab IDs for AddNumberedTab.
	Numbered      bool
	BindWorkspace GitWorkspaceMount
	// DefaultWidth overrides the shell's default right-panel width in DIPs when
	// this resource is active and the user has not dragged the divider.
	DefaultWidth float32
	// DefaultWidthRatio overrides the shell's default right-panel width as a
	// fraction of the workspace area (0 < ratio < 1, e.g. 0.35 for 35%).
	DefaultWidthRatio float32
}

// Resources is the standalone sample catalog and metadata for built-in tabs.
// Product panels only offer their installed resource declarations.
var Resources = []Resource{
	{Kind: Browser, Icon: icons.Web, Label: "resource_browser", Order: 10, Mods: ui.Cmd, Key: ui.KeyT},
	{Kind: Terminal, Icon: icons.Terminal, Label: "terminal", Order: 20, Mods: ui.Ctrl, Key: ui.KeyBackquote},
	{Kind: Files, Icon: icons.Folder, Label: "files", Order: 30, Mods: ui.Cmd, Key: ui.KeyP},
	{Kind: Changes, Icon: icons.Network, Label: "git", Order: 40, Mods: ui.Ctrl | ui.Shift, Key: ui.KeyG},
	{Kind: History, Icon: icons.Restore, Label: "git_view_history"},
	{Kind: Documents, Icon: icons.FileText, Label: "market_category_documents"},
}

// ResourceOf returns a kind's resource.
func ResourceOf(k Kind) Resource {
	for _, r := range Resources {
		if r.Kind == k {
			return r
		}
	}
	return Resource{Kind: k}
}

// Overflow is how many tabs the strip shows before its chevron lists them
// all.
const Overflow = 4

// Tab is an open item: a kind and which one of it. A file and a diff are
// by their path, each its own tab (ID "" until the shown project names
// the item to open); History has one tab (ID ""); a document is by its
// ID, a browser page and a terminal by a number.
type Tab struct {
	// Owner disambiguates matching paths in a merged strip only. Parked
	// panels and persisted tabs always use the original unqualified path.
	Owner string `json:"-"`
	Kind  Kind   `json:"kind"`
	ID    string `json:"id,omitempty"`
}

func (t Tab) Unscoped() Tab {
	t.Owner = ""
	return t
}

// Opened adds t to the tabs, at the end, unless it is open already.
func Opened(tabs []Tab, t Tab) []Tab {
	if slices.Contains(tabs, t) {
		return tabs
	}
	return append(slices.Clone(tabs), t)
}

// Closed takes t out of the tabs and returns the tab chosen after: the
// active one when another closed, else the previous tab to the left (or the
// new first tab when closing index 0); the zero Tab when none is left.
func Closed(tabs []Tab, t, active Tab) ([]Tab, Tab) {
	out, _, next := ClosedWithHistory(tabs, nil, t, active)
	return out, next
}

// ClosedWithHistory takes t out of tabs and history and picks the next active
// tab: the active one when another closed, else the most recently visited
// remaining tab in history, else the left neighbor (or out[0]).
func ClosedWithHistory(tabs, history []Tab, t, active Tab) ([]Tab, []Tab, Tab) {
	idx := slices.Index(tabs, t)
	out := slices.DeleteFunc(slices.Clone(tabs), func(o Tab) bool { return o == t })
	hist := slices.DeleteFunc(slices.Clone(history), func(o Tab) bool { return o == t || !slices.Contains(out, o) })
	if len(out) == 0 {
		return out, nil, Tab{}
	}
	if active != t && slices.Contains(out, active) {
		return out, hist, active
	}
	for i := len(hist) - 1; i >= 0; i-- {
		if slices.Contains(out, hist[i]) {
			return out, hist, hist[i]
		}
	}
	if idx > 0 {
		return out, hist, out[min(idx-1, len(out)-1)]
	}
	return out, hist, out[0]
}

// State is the panel's own UI state over the preview workspace: one flat
// row of tabs, each an open item, and the resources no project keeps.
// Files and Git keep theirs in the shown Project, shared with their pages.
type State struct {
	updates          panelUpdates
	resources        []Resource
	baseResources    []Resource
	dynamicResources []Resource
	createResource   func(Kind) bool
	ShortcutBinding  func(Resource) (ui.Modifiers, ui.Key)
	Actions          *Actions
	TerminalActions  *TerminalActions
	BrowserActions   *BrowserActions
	ComputerActions  *ComputerActions
	ComputerView     ComputerCanvasView
	documentView     func(*ui.Context, string) bool
	historyConfirm   confirm
	Live             bool
	// Demo is the demo conversations' panel: its terminal shows the demo's
	// screen and its browser the demo's page, as no shell starts and nothing
	// is loaded.
	Demo       bool
	HasProject bool
	// Session reports that the live conversation shown has a session: an
	// unsent draft has no checkpoints or documents to list (lists).
	Session bool
	// Worktree reports that the live conversation shown has a worktree on a
	// connected Node, where a terminal can start: an unsent chat without a
	// project has none, so Terminal is not offered there (lists).
	Worktree bool
	// Scope names the active native module panel scope (e.g. a Bot or Group
	// chat page), empty on the conversation page.
	Scope string
	// ResolveTab scopes an explicit open in a split. TabProject keeps
	// project-local operations on the workspace owning the given tab.
	ResolveTab func(Tab) Tab
	TabProject func(Tab) *Project
	// OpenRelated opens a file or diff from the currently shown project.
	OpenRelated func(Tab)
	// TabOwner labels the split pane that owns the tab and reports focus.
	TabOwner      func(c *ui.Context, t Tab) (label string, focused bool)
	closing       Tab // tab waiting for confirmation
	closingEditor *editorCloseRequest
	Data          *preview.Workspace
	Tabs          []Tab
	Active        Tab
	tabHistory    []Tab
	syncSeen      map[Tab]bool
	opened        []Kind // kinds of the tabs opened since TakeOpened
	// Paged is the resource a page of the same project shows, "" for
	// none: that page owns the resource's scrolling (Page).
	Paged Kind
	// The workspace keeps the editors, but the strip is conversation-scoped.
	// A new mount or an explicit clear excludes the project's existing tabs
	// from automatic import; new project items can still appear in this scope.
	pr, bound *Project // available now, and last bound in this mount
	isolated  bool
	ignored   []Tab

	// Cwd is the folder a new terminal starts in, the shown project's
	// (the shell sets it).
	Cwd               string
	pages             int                          // browser pages and terminals opened, for their IDs
	artifacts         map[string]conversation.File // the conversation files previewed, by ID
	artifactCallbacks ArtifactCallbacks
	children          map[string]string // the subagent sessions open, their titles by ID
	pagesOf           map[string]*page  // the browser tabs' addresses and history, by ID
	focusAddress      string            // browser tab waiting to focus its address
	terms             map[string]*term  // the terminal tabs' state, by ID
	// Child builds a subagent's session in its tab, the transcript the shell
	// owns.
	Child func(c *ui.Context, id string)
	// Focus puts the keyboard focus in the pane that hosts the panel, as
	// the host sets it.
	Focus func(c *ui.Context)
	// OnEmpty is called when an explicit tab close removes the last tab.
	OnEmpty func()
	// OnCloseConfirmed records the origin of an explicit asynchronous close.
	OnCloseConfirmed func(Tab)
	// Deprecated: use OnCloseConfirmed. Retained for RegisterTerminal callers.
	OnTerminalClose func(Tab)
	// SharedItem reports whether another panel still uses a project item.
	SharedItem func(*Project, Tab) bool
	moduleTabs map[Tab]*ModuleTab
}

// ModuleTab is a dynamic tab registered by a native desktop module.
type ModuleTab struct {
	// HeaderActions draws controls for the active tab before the resource menu.
	HeaderActions     func(*ui.Context)
	OwnsInset         bool
	Title             string
	TitleFunc         func() string
	Icon              *ui.SVG
	Busy              bool
	BusyFunc          func() bool
	Render            func(*ui.Context)
	OnClose           func()
	DefaultWidth      float32
	DefaultWidthRatio float32
}

func resolvePanelDefaultWidth(ratio, width, room float32) float32 {
	if ratio > 0 && ratio < 1 && room > 0 {
		return room * ratio
	}
	if width > 0 {
		return width
	}
	return 0
}

// ActiveDefaultWidth returns the active tab's declared default width for the
// given workspace room (preferring DefaultWidthRatio when set), or 0 to use
// the shell's default panel width.
func (s *State) ActiveDefaultWidth(room float32) float32 {
	if s == nil || s.Active == (Tab{}) {
		return 0
	}
	if mt := s.moduleTabs[s.Active]; mt != nil {
		if w := resolvePanelDefaultWidth(mt.DefaultWidthRatio, mt.DefaultWidth, room); w > 0 {
			return w
		}
	}
	for _, r := range s.resources {
		if r.Kind == s.Active.Kind {
			return resolvePanelDefaultWidth(r.DefaultWidthRatio, r.DefaultWidth, room)
		}
	}
	for _, r := range Resources {
		if r.Kind == s.Active.Kind {
			return resolvePanelDefaultWidth(r.DefaultWidthRatio, r.DefaultWidth, room)
		}
	}
	return 0
}

// OpenModuleTab registers or updates a module-owned tab and activates it.
func (s *State) OpenModuleTab(t Tab, mt ModuleTab) {
	if s.moduleTabs == nil {
		s.moduleTabs = map[Tab]*ModuleTab{}
	}
	copyTab := mt
	s.moduleTabs[t] = &copyTab
	s.Show(t)
}

// UpdateModuleTab updates an already-registered module tab in place.
func (s *State) UpdateModuleTab(t Tab, mt ModuleTab) bool {
	defer s.updates.notify()
	if s.moduleTabs == nil || s.moduleTabs[t] == nil {
		return false
	}
	copyTab := mt
	s.moduleTabs[t] = &copyTab
	return true
}

// CloseModuleTab closes and unregisters a module-owned tab.
func (s *State) CloseModuleTab(t Tab) bool {
	defer s.updates.notify()
	if s.moduleTabs == nil {
		return false
	}
	_, registered := s.moduleTabs[t]
	if !registered && !slices.Contains(s.Tabs, t) {
		return false
	}
	if slices.Contains(s.Tabs, t) {
		s.remove(t)
	} else {
		mt := s.moduleTabs[t]
		delete(s.moduleTabs, t)
		if mt != nil && mt.OnClose != nil {
			mt.OnClose()
		}
	}
	return true
}

// ActiveOwnsInset reports whether the tab controls its own horizontal spacing.
func (s *State) ActiveOwnsInset() bool {
	t := s.Active
	if mt := s.moduleTabs[t]; mt != nil {
		return mt.OwnsInset
	}
	if resource, ok := s.resource(t.Kind); ok && resource.OwnsInset {
		return true
	}
	// A preview owns its viewport, including any margins inside the document.
	switch t.Kind {
	case Artifact, Documents:
		return true
	case Files:
		pr := s.projectOf(t)
		return pr != nil && pr.HasFilePreview(t.ID)
	}
	return false
}

// IsModuleTab reports whether t is a dynamic module-owned tab.
func (s *State) IsModuleTab(t Tab) bool {
	return s.moduleTabs != nil && s.moduleTabs[t] != nil
}

func New(w *preview.Workspace) *State {
	return &State{Data: w, resources: []Resource{}}
}

// NewSample explicitly installs isolated resources for a standalone sample.
func NewSample(w *preview.Workspace) *State {
	state := New(w)
	resources := slices.Clone(Resources)
	if !terminalEnabled {
		resources = slices.DeleteFunc(resources, func(r Resource) bool { return r.Kind == Terminal })
	}
	for i := range resources {
		r := &resources[i]
		switch r.Kind {
		case Browser:
			r.Numbered, r.New, r.Render = true, (*State).OpenBrowserTab, RenderBrowserSample
			r.Title, r.Busy, r.Release = BrowserTitle, BrowserBusy, ReleaseBrowserTab
		case Terminal:
			r.Available = func(s *State) bool { return !s.Live || s.Worktree || s.Scope != "" }
			r.Numbered, r.Open, r.Render = true, OpenTerminalTab, RenderTerminalTab
			r.ConfirmClose, r.Release, r.Find = fixtureTerminalClose, ReleaseTerminalTab, FindTerminalTab
		case Files, Changes:
			r.Render = RenderProjectResource
		}
	}
	state.SetResources(resources)
	return state
}

// Open shows a resource from the launcher, the "+" menu or a shortcut.
// By default it focuses an existing tab or opens the first one.
func (s *State) Open(k Kind) {
	defer s.updates.notify()
	resource, exists := s.resource(k)
	if exists {
		if resource.Available != nil && !resource.Available(s) {
			return
		}
		if resource.Open != nil {
			resource.Open(s)
			return
		}
	}
	if !s.ValidTab(Tab{Kind: k}) {
		return
	}
	if item(k) {
		// The project's item shown last; the panel names it as it syncs
		// when no project is known yet.
		s.Show(Tab{Kind: k, ID: s.shown(k)})
		return
	}
	for _, t := range s.Tabs {
		if t.Kind == k {
			s.Show(t)
			return
		}
	}
	switch k {
	case Documents:
		// Without a document the tab shows the empty state, and takes the
		// first document once there is one (nameDocument).
		t := Tab{Kind: Documents}
		if len(s.Data.Documents) > 0 {
			t.ID = s.Data.Documents[0].ID
		}
		s.Show(t)
	default:
		if resource.New != nil {
			resource.New(s)
			return
		}
		s.Show(Tab{Kind: k})
	}
}

// New explicitly requests another tab, even if the resource's launcher entry
// is unavailable. An installed resource can report why it cannot open.
func (s *State) New(k Kind) {
	defer s.updates.notify()
	if resource, exists := s.resource(k); exists {
		if resource.New != nil {
			resource.New(s)
		} else if resource.Open != nil {
			resource.Open(s)
		}
	}
}

func (s *State) projectOf(t Tab) *Project {
	if s.TabProject != nil {
		return s.TabProject(t)
	}
	return s.pr
}

// Show shows t, opening its tab if needed.
func (s *State) Show(t Tab) {
	defer s.updates.notify()
	if s.ResolveTab != nil {
		t = s.ResolveTab(t)
	}
	if !s.ValidTab(t) {
		return
	}
	if s.Active != (Tab{}) && s.Active != t && slices.Contains(s.Tabs, s.Active) {
		s.recordActive(s.Active)
	}
	// A file or diff opens in the passing tab, in the place of the one
	// that passed before.
	if pr := s.projectOf(t); pr == nil && s.TabProject != nil && item(t.Kind) {
		// This owner has not been mounted yet. Restore its items on the
		// next bind, even if the sibling shares the same project.
		s.bound = nil
	} else if item(t.Kind) && t.ID != "" && pr != nil {
		old := Tab{Kind: t.Kind, ID: *pr.passingOf(t.Kind)}
		pr.show(t.Kind, t.ID)
		if i := slices.Index(s.Tabs, old); old.ID != "" && i >= 0 && s.projectOf(old) == pr && !slices.Contains(pr.items(t.Kind), old.ID) && !slices.Contains(s.Tabs, t) {
			s.Tabs = slices.Clone(s.Tabs)
			s.Tabs[i] = t
			s.tabHistory = slices.DeleteFunc(s.tabHistory, func(o Tab) bool { return o == old })
		}
	}
	if !slices.Contains(s.Tabs, t) {
		s.opened = append(s.opened, t.Kind)
	}
	s.Tabs, s.Active = Opened(s.Tabs, t), t
	s.recordActive(t)
	s.Reserve(t)
}

// passes reports whether t's tab only passes: a file's or a diff's, until
// kept. A terminal, a browser page and the others are opened on purpose and
// kept.
func (s *State) passes(t Tab) bool {
	pr := s.projectOf(t)
	return item(t.Kind) && pr != nil && pr.passes(t.Kind, t.ID)
}

// keeper is t's keep and release, nil for a tab that is always kept.
func (s *State) keeper(t Tab) (keep, release func()) {
	pr := s.projectOf(t)
	if !item(t.Kind) || pr == nil || t.ID == "" {
		return nil, nil
	}
	return func() { pr.keep(t.Kind, t.ID); pr.updates.notify() }, func() { pr.release(t.Kind, t.ID); pr.updates.notify() }
}

// History returns a copy of the panel's most-recently-visited tab order.
func (s *State) History() []Tab {
	return slices.Clone(s.tabHistory)
}

func (s *State) recordActive(t Tab) {
	if t == (Tab{}) {
		return
	}
	s.tabHistory = slices.DeleteFunc(s.tabHistory, func(o Tab) bool { return o == t })
	s.tabHistory = append(s.tabHistory, t)
}

func (s *State) closeTab(t Tab) {
	s.Tabs, s.tabHistory, s.Active = ClosedWithHistory(s.Tabs, s.tabHistory, t, s.Active)
	s.recordActive(s.Active)
}

// DropTab removes t from the mounted strip while updating MRU history.
func (s *State) DropTab(t Tab) {
	defer s.updates.notify()
	s.closeTab(t)
}

// Mount replaces the strip without closing the outgoing conversation's resources.
func (s *State) Mount(tabs []Tab, active Tab) {
	s.MountWithHistory(tabs, active, nil)
}

// MountWithHistory replaces the strip and restores its MRU tab history.
func (s *State) MountWithHistory(tabs []Tab, active Tab, history []Tab) {
	defer s.updates.notify()
	s.cancelClose()
	s.keepProjectTabs()
	s.pr, s.bound, s.ignored = nil, nil, nil
	s.isolated = true
	s.Tabs = nil
	s.tabHistory = nil
	for _, t := range tabs {
		if s.ValidTab(t) {
			s.Tabs = Opened(s.Tabs, t)
		}
	}
	s.Reserve(s.Tabs...)
	s.Active = Tab{}
	if slices.Contains(s.Tabs, active) {
		s.Active = active
	} else if len(s.Tabs) > 0 {
		s.Active = s.Tabs[len(s.Tabs)-1]
	}
	for _, h := range history {
		if slices.Contains(s.Tabs, h) {
			s.recordActive(h)
		}
	}
	s.recordActive(s.Active)
}

// Clear closes the strip, not the resources shared with the workspace. File
// drafts stay in the project's editors, and terminal shells stay on the Node.
func (s *State) Clear() {
	defer s.updates.notify()
	s.cancelClose()
	s.keepProjectTabs()
	for _, t := range s.Tabs {
		s.DetachTab(t)
	}
	s.isolated, s.ignored = true, projectTabs(s.bound)
	s.Tabs, s.Active, s.tabHistory = nil, Tab{}, nil
}

func (s *State) keepProjectTabs() {
	for _, t := range s.Tabs {
		s.keepProjectTab(t)
	}
}

func (s *State) keepProjectTab(t Tab) {
	pr := s.bound
	if s.TabProject != nil {
		pr = s.projectOf(t)
	}
	if pr == nil || !item(t.Kind) || t.ID == "" {
		return
	}
	if t.Kind == Files {
		if editor := pr.Files.items[t.ID]; editor != nil {
			pr.syncDocument(t.ID, editor)
		}
	}
	pr.keep(t.Kind, t.ID)
}

func (s *State) cancelClose() {
	s.closing = Tab{}
	s.cancelEditorClose()
}

func (s *State) cancelEditorClose() {
	if s.closingEditor != nil && s.pr != nil && s.pr.closing == s.closingEditor {
		s.pr.closing = nil
	}
	s.closingEditor = nil
}

// Valid reports whether the panel shows t's kind: a tab saved by an
// older build may name one it no longer opens.
func (t Tab) Valid() bool {
	switch t.Kind {
	case Artifact, Subagent:
		return true
	}
	for _, r := range Resources {
		if r.Kind == t.Kind {
			return true
		}
	}
	return false
}

// Close closes t's tab, or lets its resource confirm an asynchronous close.
// It reports whether a tab is left.
func (s *State) Close(t Tab) bool {
	return s.close(t, false)
}

func (s *State) close(t Tab, keepTree bool) bool {
	defer s.updates.notify()
	if !slices.Contains(s.Tabs, t) {
		return len(s.Tabs) > 0
	}
	if s.closeConfirmation(t).Close != nil {
		s.closing = t
		return true
	}
	remove := func() {
		if keepTree && s.Active == t {
			// Closing the last document from its card leaves the browser open.
			// Do this only after any unsaved changes have been resolved.
			next := Tab{Kind: Files}
			for _, other := range s.Tabs {
				if other != t && other.Kind == Files && s.projectOf(other) == s.projectOf(t) {
					next = other.Unscoped()
				}
			}
			s.showRelated(next)
		}
		s.remove(t)
	}
	if pr := s.projectOf(t); item(t.Kind) && t.ID != "" {
		switch {
		case pr == nil || s.SharedItem != nil && s.SharedItem(pr, t):
			s.keepProjectTab(t)
			s.ignored = Opened(s.ignored, t.Unscoped())
		case t.Kind == Files:
			previous := pr.closing
			if pr.requestEditorClose(t.ID, func() {
				s.closingEditor = nil
				pr.Files.Close(t.ID)
				remove()
			}) {
				if previous == nil {
					// The action dialog belongs to the file's project. Bring a
					// background workspace into view before awaiting its reply.
					if s.pr != pr {
						s.Show(t)
						s.BindProject(pr)
					}
					s.closingEditor = pr.closing
				}
				return true
			}
			pr.Files.Close(t.ID)
		case t.Kind == Changes:
			pr.Git.Close(t.ID)
		}
	}
	remove()
	return len(s.Tabs) > 0
}

func (s *State) remove(t Tab) {
	if !slices.Contains(s.Tabs, t) {
		return
	}
	s.closeTab(t)
	s.DiscardTabChrome(t)
	if len(s.Tabs) == 0 && s.OnEmpty != nil {
		s.OnEmpty()
	}
}

// lists reports whether the launcher and the "+" menu offer k. Checkpoints
// and session documents have their own entry points, not launcher entries.
func (s *State) lists(k Kind) bool {
	if k == History || k == Documents {
		return false
	}
	resource, exists := s.resource(k)
	return exists && !resource.HiddenFromMenu && (resource.Available == nil || resource.Available(s))
}

// Offers reports whether the conversation shown can open k: a shortcut opens
// only what the launcher lists.
func (s *State) Offers(k Kind) bool { return s.lists(k) }

// nameDocument gives the Documents tab opened without a document the first
// one, once the session has any.
func (s *State) nameDocument() {
	blank := Tab{Kind: Documents}
	i := slices.Index(s.Tabs, blank)
	if i < 0 || len(s.Data.Documents) == 0 {
		return
	}
	first := Tab{Kind: Documents, ID: s.Data.Documents[0].ID}
	if slices.Contains(s.Tabs, first) {
		s.Tabs = slices.Delete(slices.Clone(s.Tabs), i, i+1)
	} else {
		s.Tabs = slices.Clone(s.Tabs)
		s.Tabs[i] = first
	}
	if s.Active == blank {
		s.Active = first
	}
}

// item reports whether k's tabs are a project's files or diffs.
func item(k Kind) bool { return k == Files || k == Changes }

// shown is the shown project's item of k shown last, "" without one.
func (s *State) shown(k Kind) string {
	if s.pr == nil {
		return ""
	}
	return s.pr.shown(k)
}

// BindProject binds the current workspace before it or the panel modifies its
// items. A mounted strip brings its own tabs, not another conversation's.
func (s *State) BindProject(pr *Project) {
	if s.pr != pr {
		s.cancelEditorClose()
	}
	s.pr = pr
	if pr == nil {
		return
	}
	if s.bound == pr {
		return
	}
	if s.isolated {
		s.ignored = projectTabs(pr)
	}
	if s.bound == nil || s.TabProject != nil {
		for _, t := range s.Tabs {
			if item(t.Kind) && t.ID != "" && s.projectOf(t) == pr {
				pr.retain(t)
			}
		}
		if item(s.Active.Kind) && s.Active.ID != "" && slices.Contains(s.Tabs, s.Active) && s.projectOf(s.Active) == pr {
			pr.show(s.Active.Kind, s.Active.ID)
		}
	}
	s.bound = pr
}

func projectTabs(pr *Project) []Tab {
	var tabs []Tab
	if pr != nil {
		for _, k := range []Kind{Files, Changes} {
			for _, id := range pr.items(k) {
				tabs = append(tabs, Tab{Kind: k, ID: id})
			}
		}
	}
	return tabs
}

// Sync reflects changes to project items in the mounted strip. Without a
// project the tabs stay and show the project prompt.
func (s *State) Sync(pr *Project) {
	s.BindProject(pr)
	if pr == nil {
		return
	}
	// Reuse the unchanged prefix without ever writing into a parked strip.
	// Only materialize a replacement on the first difference.
	var tabs []Tab
	matched := 0
	seen := s.syncSeen
	if seen == nil {
		seen = make(map[Tab]bool, len(s.Tabs))
	}
	add := func(t Tab) {
		if seen[t] {
			return
		}
		seen[t] = true
		if tabs == nil {
			if matched < len(s.Tabs) && s.Tabs[matched] == t {
				matched++
				return
			}
			tabs = make([]Tab, matched, max(matched+1, len(s.Tabs)))
			copy(tabs, s.Tabs[:matched])
		}
		tabs = append(tabs, t)
	}
	for _, t := range s.Tabs {
		if !s.ValidTab(t) {
			continue
		}
		if item(t.Kind) && s.projectOf(t) == pr {
			// A file still visible in another strip must not reopen over
			// the empty tree after the local document card closes.
			shown := t
			shown.ID = pr.shown(t.Kind)
			if t.ID == "" && shown.ID != "" && (t.Kind != Files || !slices.Contains(s.ignored, shown.Unscoped()) || slices.Contains(s.Tabs, shown)) {
				pr.show(t.Kind, shown.ID)
				if s.Active == t {
					s.Active = shown
				}
				t = shown
			}
			if t.ID != "" && !slices.Contains(pr.items(t.Kind), t.ID) {
				continue
			}
		}
		add(t)
	}
	for _, k := range []Kind{Files, Changes} {
		if !s.ValidTab(Tab{Kind: k}) {
			continue
		}
		for _, id := range pr.items(k) {
			t := Tab{Kind: k, ID: id}
			if seen[t] || slices.Contains(s.ignored, t) || s.projectOf(t) != pr {
				continue
			}
			// After the first owner closes a shared path, the other owner's
			// scoped tab still represents this item. Keep its stable key.
			if s.TabProject != nil && slices.ContainsFunc(s.Tabs, func(other Tab) bool {
				return other.Owner != "" && other.Unscoped() == t && s.projectOf(other) == pr && seen[other]
			}) {
				continue
			}
			add(t)
		}
	}
	if len(seen) <= 512 && len(s.Tabs) <= 512 {
		clear(seen)
		s.syncSeen = seen
	} else {
		s.syncSeen = nil
	}
	if tabs == nil && matched != len(s.Tabs) {
		tabs = slices.Clone(s.Tabs[:matched])
	}
	if tabs != nil {
		if !slices.Contains(tabs, s.Active) {
			_, s.tabHistory, s.Active = ClosedWithHistory(s.Tabs, s.tabHistory, s.Active, s.Active)
			if !slices.Contains(tabs, s.Active) && len(tabs) > 0 {
				s.Active = tabs[0]
			}
			s.recordActive(s.Active)
		}
		s.Tabs = tabs
	}
}

// owns reports whether the panel owns the scrolling of t's resource,
// which a page of the same project showing it takes over.
func (s *State) owns(t Tab) bool {
	switch t.Kind {
	case Files:
		return s.Paged != Files
	case Changes:
		return s.Paged != Changes
	}
	return true
}
