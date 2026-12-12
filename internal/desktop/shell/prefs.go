package shell

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/onboarding"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
)

// Prefs are the window's UI preferences that come back after a relaunch:
// the columns' widths and openness, the panel's tabs, the projects closed
// in the sidebar, and the preview's rail. They are UI state, not user
// data; the preview's conversations are never written.
//
// The file is one for the preview and every profile. A profile keeps its
// rail's order and pins in its own preferences (FeaturePreferences), so a
// live window neither reads Features and Unpinned nor changes them: it
// writes back the ones it loaded.
type Prefs struct {
	NavWidth float32 `json:"navWidth"`
	NavOpen  bool    `json:"navOpen"`
	// OverviewHidden is retained for profiles shared with older versions.
	OverviewHidden bool        `json:"overviewHidden,omitempty"`
	PanelWidth     float32     `json:"panelWidth"`
	PanelOpen      bool        `json:"panelOpen"`
	PanelTabs      []panel.Tab `json:"panelTabs,omitempty"`
	PanelTab       panel.Tab   `json:"panelTab"`
	// PanelOf is the conversation PanelTabs, PanelTab and PanelOpen belong
	// to, the one shown last; empty in a file from before the panel belonged
	// to conversations, whose tabs the first conversation shown takes.
	PanelOf string `json:"panelOf,omitempty"`
	// Panels are the other conversations' panels (panels.go).
	Panels           map[string]ConversationPanel    `json:"panels,omitempty"`
	PluginWorkspaces map[string]PluginWorkspacePrefs `json:"pluginWorkspaces,omitempty"`
	Collapsed        []string                        `json:"collapsed,omitempty"`
	// SessionOrder is the preview's sidebar order, a session_order value; a
	// profile keeps its own in its preferences.
	SessionOrder string   `json:"sessionOrder,omitempty"`
	Features     []string `json:"features,omitempty"` // the rail's order
	Unpinned     []string `json:"unpinned,omitempty"` // features off the rail
	// WelcomeSeen is whether the welcome guide was dismissed; nil in a file from
	// before it counts as seen, and no file at all as a first launch.
	WelcomeSeen *bool `json:"welcomeSeen,omitempty"`
	// Panes are the split workspace's groups, each a layout tree.
	Panes []*panes.Node `json:"panes,omitempty"`
	// Tabs are the sessions and terminals kept as tabs beside the groups.
	Tabs []panes.Target `json:"tabs,omitempty"`
	// TabOrder is the header tabs' opening order, each by its first target.
	TabOrder []panes.Target `json:"tabOrder,omitempty"`
	// WorkspaceTerminals are independent main terminal surfaces. They hold no
	// process state or conversation ownership.
	WorkspaceTerminals []WorkspaceTerminal `json:"workspaceTerminals,omitempty"`
	// DiffSplit is the window's diff layout: side by side when set, else
	// unified, as before the choice.
	DiffSplit bool `json:"diffSplit,omitempty"`
	// ListShare is the stacked list's share of the height (panel.pair);
	// absent, as in a file from before, is the first share.
	ListShare float32 `json:"listShare,omitempty"`
}

// PrefsFile is the preferences' file name in the app's user data folder,
// beside MyGo's window-state.json, which keeps the window's bounds.
const PrefsFile = "ui-state.json"

// DefaultPrefs are the first launch's.
func DefaultPrefs() Prefs {
	return Prefs{NavWidth: NavWidth, NavOpen: true}
}

// LoadPrefs reads the preferences in dir, or the defaults when there are
// none or they do not parse. Widths out of range come back clamped.
func LoadPrefs(dir string) Prefs {
	p := DefaultPrefs()
	data, err := os.ReadFile(filepath.Join(dir, PrefsFile))
	if errors.Is(err, fs.ErrNotExist) {
		seen := false
		p.WelcomeSeen = &seen
		return p
	}
	if err != nil || json.Unmarshal(data, &p) != nil {
		return DefaultPrefs()
	}
	p.NavWidth = ClampNav(p.NavWidth)
	if p.PanelWidth > 0 {
		p.PanelWidth = max(p.PanelWidth, PanelMin)
	}
	return p
}

// SavePrefs writes the preferences in dir, through a temporary file so a
// crash keeps the last ones.
func SavePrefs(dir string, p Prefs) error {
	if err := os.MkdirAll(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, PrefsFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, PrefsFile))
}

// FeaturePreferencesVersion advances whenever feature order or pin state
// changes, allowing callers to skip cloning them on unchanged frames.
func (a *App) FeaturePreferencesVersion() uint64 {
	return a.featurePrefsVersion
}

// FeaturePreferences includes saved choices for destinations this window does
// not provide, so changing its rail cannot erase those preferences.
func (a *App) FeaturePreferences() ([]string, map[string]bool) {
	pins := make(map[string]bool, len(a.unpinned))
	for id, unpinned := range a.unpinned {
		pins[id] = !unpinned
	}
	return slices.Clone(a.features), pins
}

func (a *App) SetFeaturePreferences(order []string, pins map[string]bool) {
	for id, old := range a.legacyFeatures {
		if i := slices.Index(order, old); i >= 0 && !slices.Contains(order, id) {
			order = slices.Insert(slices.Clone(order), i+1, id)
		}
		if pinned, found := pins[old]; found {
			if _, explicit := pins[id]; !explicit {
				a.unpinned[id] = !pinned
			}
		}
	}
	if len(order) > 0 {
		a.features = a.mergeFeatureOrder(order)
	}
	for id, pinned := range pins {
		f, _ := a.lookupFeature(id)
		a.unpinned[id] = !pinned && !f.Fixed
	}
	a.featurePrefsVersion++
}

func (a *App) mergeFeatureOrder(order []string) []string {
	var fixed, middle, last []string
	seen := map[string]bool{}
	add := func(id string) {
		if page := a.pageForFeature(id); id == "" || seen[id] || page != nil && page.HideRail {
			return
		}
		seen[id] = true
		f, _ := a.lookupFeature(id)
		switch {
		case f.Fixed:
			fixed = append(fixed, id)
		case f.Last:
			last = append(last, id)
		default:
			middle = append(middle, id)
		}
	}
	for _, p := range a.nativePages {
		if p.Feature.Fixed {
			add(p.Feature.ID)
		}
	}
	for _, id := range order {
		add(id)
	}
	for _, p := range a.nativePages {
		add(p.Feature.ID)
	}
	for _, id := range a.features {
		if _, available := a.pluginFeatures[id]; available {
			add(id)
		}
	}
	return append(append(fixed, middle...), last...)
}

// prefs are the preferences of the stage on the window (Prefs).
func (a *App) prefs() Prefs {
	savedPanelWidth := float32(0)
	if a.panelWidthCustomized() {
		savedPanelWidth = a.PanelWidth
	}
	p := Prefs{
		NavWidth: a.NavWidth, NavOpen: a.NavOpen, OverviewHidden: a.OverviewHidden, PanelWidth: savedPanelWidth, PanelOpen: a.PanelOpen,
		PanelTabs: a.keptTabs(a.Panel.Tabs), Collapsed: a.Sidebar.Collapsed(),
		Panels:           a.savedPanels(),
		PluginWorkspaces: a.savedPluginWorkspaces(),
		Features:         a.previewRail.features, Unpinned: a.previewRail.unpinned, SessionOrder: a.previewOrder,
		Panes: a.panes.Saved(), Tabs: slices.Clone(a.panes.Kept), TabOrder: slices.Clone(a.panes.order), WorkspaceTerminals: append([]WorkspaceTerminal(nil), a.panes.terminals...),
		DiffSplit: a.DiffSplit, ListShare: a.ListShare,
	}
	p.PanelTab = savedPanelTab(p.PanelTabs, a.Panel.Active)
	if a.panels.splitMounted {
		// In split mode every member's own tabs live in p.Panels; do not
		// duplicate the merged strip into the standalone PanelTabs fields.
		p.PanelOf, p.PanelTabs, p.PanelTab = "", nil, panel.Tab{}
	} else if a.keepsPanel(a.panels.mounted) {
		p.PanelOf = a.panels.mounted
	} else if a.panels.mounted != "" {
		// An unsent chat's panel does not outlive the window.
		p.PanelTabs, p.PanelTab, p.PanelOpen = nil, panel.Tab{}, false
	}
	if a.Preview {
		p.Features, p.Unpinned = slices.Clone(a.features), a.unpinnedList()
		p.SessionOrder = sidebar.Sort(a.Settings.Model.SessionOrder).Preference()
		p.WelcomeSeen = &a.Welcome.Seen
	}
	return p
}

// SetPrefs applies preferences, as at start-up.
func (a *App) SetPrefs(p Prefs) {
	a.NavWidth, a.NavOpen = ClampNav(p.NavWidth), p.NavOpen
	a.OverviewHidden = p.OverviewHidden
	a.pluginWorkspaces = make(map[string]*PluginWorkspacePrefs, len(p.PluginWorkspaces))
	for key, value := range p.PluginWorkspaces {
		value.Width = min(max(value.Width, 0), 480)
		a.pluginWorkspaces[key] = &value
	}
	for id, old := range a.legacyFeatures {
		page := a.pageForFeature(id)
		for key, value := range p.PluginWorkspaces {
			if layout, ok := strings.CutPrefix(key, old+"/"); ok && layout != "" {
				next := id + "/" + layout
				if page != nil && page.Resource != "" && page.LegacyWorkspace == layout {
					next = id
				}
				if _, explicit := a.pluginWorkspaces[next]; !explicit {
					copy := value
					copy.Width = min(max(copy.Width, 0), 480)
					a.pluginWorkspaces[next] = &copy
				}
			}
		}
	}
	a.DiffSplit, a.ListShare = p.DiffSplit, p.ListShare
	a.restorePanels(p)
	a.Sidebar.SetCollapsed(p.Collapsed)
	if a.Preview {
		// Merged as a profile's are: a saved order keeps the fixed features
		// in place and gains the ones added since.
		pins := map[string]bool{}
		for _, f := range p.Features {
			pins[f] = true
		}
		for _, f := range p.Unpinned {
			pins[f] = false
		}
		a.SetFeaturePreferences(p.Features, pins)
		a.Settings.Model.SessionOrder = int(sidebar.SortOf(p.SessionOrder))
	} else {
		a.previewRail.features, a.previewRail.unpinned = slices.Clone(p.Features), slices.Clone(p.Unpinned)
		a.previewOrder = p.SessionOrder
	}
	a.panes.terminals = nil
	for _, terminal := range p.WorkspaceTerminals {
		if terminal.ID != "" && a.HasWorkspacePane(panes.Terminal) && !a.HasWorkspaceTerminal(terminal.ID) {
			a.panes.terminals = append(a.panes.terminals, terminal)
		}
	}
	// The terminal surfaces are known before restoring split groups. Old
	// right-panel terminal tabs no longer supply workspace panes. The layout
	// read back keeps IDs alone, so its panes have no host yet.
	a.panes.hosts = nil
	a.panes.Restore(p.Panes)
	a.panes.Kept = slices.Clone(p.Tabs)
	a.panes.order = slices.Clone(p.TabOrder)
	a.prunePanes()
	if a.Preview && p.WelcomeSeen != nil && !*p.WelcomeSeen {
		a.Welcome = onboarding.Guide{Open: true}
	}
}

// keeps reports whether a panel tab comes back after a relaunch. A file's
// preview and a subagent's session show what their conversation loaded, which
// a new window does not have: their tabs would come back empty.
func (a *App) keeps(t panel.Tab) bool {
	return a.Panel.ValidTab(t) && t.Kind != panel.Artifact && t.Kind != panel.Subagent && !a.Panel.IsModuleTab(t)
}

func savedPanelTab(tabs []panel.Tab, active panel.Tab) panel.Tab {
	if slices.Contains(tabs, active) {
		return active
	}
	if len(tabs) > 0 {
		return tabs[len(tabs)-1]
	}
	return panel.Tab{}
}

func (a *App) keptTabs(tabs []panel.Tab) []panel.Tab {
	var out []panel.Tab
	for _, t := range tabs {
		if a.keeps(t) {
			out = append(out, t)
		}
	}
	return out
}

// Shell width rules.

// ClampNav keeps the sidebar's width in 200..320.
func ClampNav(w float32) float32 { return min(max(w, NavMin), NavMax) }

// PanelFits reports whether the right panel shows beside the main column
// in a window w wide: the rail, the sidebar and 320 for the conversation
// leave it its width. A narrow window hides it without closing it.
func PanelFits(w, nav, panel float32) bool {
	return w >= RailWidth+nav+MainMin+panel
}

// ClampPanel keeps the panel's width in 360 and what leaves the
// conversation 320.
func ClampPanel(width, w, nav float32) float32 {
	return max(min(width, w-RailWidth-nav-MainMin), PanelMin)
}
