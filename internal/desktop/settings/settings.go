// Package settings implements the settings navigation, page frame and shared view model.
package settings

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Section identifies a settings page. For native pages it is the title's i18n key.
type Section string

const (
	General      Section = "settings_general"
	Appearance   Section = "settings_appearance"
	Conversation Section = "settings_conversation"
	Shortcuts    Section = "settings_shortcuts"
	Dictation    Section = "settings_dictation"
	Providers    Section = "settings_providers"
	Connectors   Section = "settings_connectors"
	Teams        Section = "settings_teams"
	Plugins      Section = "settings_plugins"
	Skills       Section = "settings_skills"
	Knowledge    Section = "settings_knowledge"
	Memory       Section = "settings_memory"
	Media        Section = "settings_media"
	Decision     Section = "settings_decision"
	Terminal     Section = "settings_terminal"
	Search       Section = "settings_search"
	Browser      Section = "settings_browser"
	Computer     Section = "settings_computer"
	Connections  Section = "settings_connections"
	Hooks        Section = "hooks_settings"
	Runtime      Section = "settings_runtime"
	OCR          Section = "settings_ocr"
	Permissions  Section = "settings_permissions"
	Backup       Section = "settings_backup"
	About        Section = "settings_about"
	// Experimental holds the development and debugging settings.
	Experimental Section = "settings_experimental"
)

// Item is a section in the navigation with its icon (Section::icon).
type Item struct {
	Section Section
	Icon    *ui.SVG
}

// Groups lists built-in items and the group order shared by all settings pages.
var Groups = []struct {
	Title string
	Items []Item
}{
	{"settings_group_app", []Item{{General, icons.Settings}, {Appearance, icons.Palette}, {Conversation, icons.Chat}, {Shortcuts, icons.Command}}},
	{"settings_group_ai", []Item{
		{Plugins, icons.Gallery},
	}},
	{"settings_group_tools", nil},
	{"settings_group_system", []Item{
		{Permissions, icons.Settings2}, {Backup, icons.Upload}, {Experimental, icons.Code}, {About, icons.Info},
	}},
}

// State holds the current settings section and the window's settings view model.
type State struct {
	route          *ui.Signal[routeKey]
	floating       *ui.Signal[*FloatingEditor]
	floatingEpoch  uint64
	HideMicrophone bool
	Section        Section
	SectionChanged func() // Ask the window to switch its live page bindings.
	Query          string // the providers' search
	// Details is the extension details page shown in the right column, nil for
	// none.
	Details     *Detail
	Floating    *FloatingEditor
	nativePages []NativePage
	nativeState map[Section]any
	pluginPages []PluginPage
	*Model
}

// New opens on General, as Workspace does, over the preview's settings.
func New() *State { return &State{Section: General, Model: NewModel(preview.SettingsData())} }

// NewLive has controller defaults and no preview fixtures or simulated loads.
func NewLive() *State {
	return &State{Section: General, Model: &Model{Live: true, Keys: NewKeys(), Toast: 1,
		MarketCatalog: MarketCatalog{},
		Notify:        [4]bool{true, true, true, true}, TextSize: DefaultTextSize, SessionOrder: 1, FontSize: 14, PasteProtection: true}}
}

// Nav builds the settings navigation in place of the sessions.
func Nav(c *ui.Context, s *State) {
	// Controller updates and new render callbacks do not change the menu.
	// Opening an entry resolves its section against the latest page registry.
	pages := ui.NewMemoFunc(func() []PluginPage {
		s.observe()
		entries := s.ContributedPages(c)
		for i := range entries {
			entries[i].Render = nil
		}
		return entries
	}, func(a, b []PluginPage) bool {
		return slices.EqualFunc(a, b, func(x, y PluginPage) bool {
			return x.Section == y.Section && x.Group == y.Group && x.Order == y.Order && x.Icon == y.Icon && x.Label == y.Label
		})
	})
	active := ui.NewMemo(func() Section { return s.routeSignal().Get().section })
	// Replace the rows on route changes, not the viewport that owns the scroll offset.
	ui.ScrollView().Key("settings-nav").Style(style.Grow(1), style.Padding(8, 12)).Children(func() {
		ui.Dynamic(func() { navigation(c, s, active.Get(), pages.Get()) })
	})
}

func navigation(c *ui.Context, s *State, active Section, pages []PluginPage) {
	p := theme.Of(c)
	for _, g := range Groups {
		entries := settingsGroupNavigation(c, g.Title, g.Items, pages)
		if len(entries) == 0 {
			continue
		}
		ui.Column().Key(g.Title).Style(style.Gap(2), style.Margin(0, 0, 12, 0)).Children(func() {
			ui.Row().Key("heading").Style(style.Width(style.Fill), style.Height(32), style.PaddingX(8), style.Align(style.Center)).Children(func() {
				label := i18n.T(c, g.Title)
				kit.Level(c, ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true)), kit.RowFont, label)
			})
			for _, entry := range entries {
				settingsNavigation(c, s, entry, entry.Section == active)
			}
		})
	}
}

// Open shows a section, or General if it is unavailable, and cancels shortcut recording.
func (s *State) Open(sec Section) {
	if !s.HasSection(sec) {
		sec = General
	}
	if s.Model != nil {
		s.Keys.Cancel()
	}
	changed := s.Section != sec
	s.Section, s.Details = sec, nil
	s.Refresh()
	if editor := s.Floating; editor != nil && !editor.Current() {
		s.CloseFloatingEditor()
	}
	if changed && s.SectionChanged != nil {
		s.SectionChanged()
	}
}

// Title is the header's title for the section.
func Title(c *ui.Context, s *State) string {
	s.observe()
	section, _, plugin := s.activePage()
	if plugin != nil {
		return plugin.Label
	}
	return i18n.T(c, string(section))
}

// Page builds the section's page in the settings frame: its title and
// description over its groups (SettingsPage).
func Page(c *ui.Context, s *State, d *preview.Data, look Look) {
	ui.Dynamic(func() {
		section, native, plugin := s.activePage()
		s.routeSignal().Get()
		renderPage(c, s, section, native, plugin, look)
	})
}

func renderPage(c *ui.Context, s *State, section Section, native *NativePage, plugin *PluginPage, look Look) {
	if previous := s.Section; section != previous {
		c.Post(func() {
			if s.Section == previous && !s.HasSection(previous) {
				s.Open(section)
			}
		})
	}
	if plugin != nil {
		if plugin.Render != nil {
			plugin.Render(c)
		} else {
			settingsTargetStatus(c, "unavailable")
		}
		return
	}
	descKey := string(section) + "_description"
	desc := i18n.T(c, descKey)
	if desc == descKey {
		desc = ""
	}
	// Each section's page starts at its top; the model pages' Available
	// tab loads the hub's next page as it nears the end (moreLibrary).
	if s.scrolled != section {
		s.scrolled, s.pageScroll = section, *ui.NewScrollState()
	}
	// The library is open while a page's Available tab shows this frame.
	s.library.open = false
	maxW := float32(kit.PageWidth)
	if native != nil && native.MaxWidth > 0 {
		maxW = native.MaxWidth
	}
	if section == Plugins && native == nil {
		maxW = 1072
	}
	var actions func()
	if native != nil && native.HeadingActions != nil {
		actions = func() { native.HeadingActions(c, s) }
	}
	kit.SettingsPage(c, section, maxW, i18n.T(c, string(section)), desc, func() {
		switch {
		case native == nil:
			builtInPage(c, s, section, look)
		case native.Render != nil:
			native.Render(c, s)
		default:
			settingsTargetStatus(c, "unavailable")
		}
		libraryDialogs(c, s.Model)
	}, actions).TrackScroll(&s.pageScroll)
}

func builtInPage(c *ui.Context, s *State, section Section, look Look) {
	switch section {
	case General:
		general(c, s.Model)
	case Appearance:
		look.Live, look.Busy = s.Live, s.Busy[BusyThemes]
		look.Actions = s.AppearanceActions
		appearance(c, look, s.Model)
	case Conversation:
		conversation(c, s.Model)
	case Shortcuts:
		shortcuts(c, &s.Keys)
	case Plugins:
		plugins(c, s)
	case Permissions:
		permissions(c, s.Model)
	case Backup:
		backup(c, s.Model)
	case About:
		about(c, s.Model)
	case Experimental:
		experimental(c, s.Model)
	}
}
