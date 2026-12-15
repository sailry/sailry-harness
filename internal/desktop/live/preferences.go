package live

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/updater"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var updateChannels = []string{"stable", "experience"}

// updateChannel is the index of the release channel in use: the saved
// choice, else the one of the running build, whose prerelease follows
// Experience.
func updateChannel(saved *string, version string) int {
	if saved == nil {
		return int(updater.InitialChannel(version))
	}
	return max(0, slices.Index(updateChannels, *saved))
}

func (r *Runtime) applyPreferences() {
	d := r.Preferences.Data
	a, m := r.App, r.App.Settings.Model
	m.Notify, m.SidebarMetrics = d.Notifications, d.SidebarMetrics
	// Demo is a developer launch mode, not a persisted user preference.
	m.DemoMode = false
	m.Language, m.MessageDisplay, m.MessageSendMode, m.SessionOrder = 0, 0, 0, int(sidebar.SortUpdated)
	version := m.Version
	if version == "" {
		version = link.CurrentProductVersion()
	}
	m.Channel = updateChannel(d.UpdateChannel, version)
	m.Updater.Mirrors = slices.Clone(d.UpdateMirrors)
	m.TextSize = settings.DefaultTextSize
	m.SpeechLanguage = max(0, slices.Index(preferences.DictationLanguages, d.DictationLanguage()))
	if d.Language != nil {
		m.Language = max(0, slices.Index(preferences.Languages, *d.Language))
	}
	for i, seconds := range settings.ToastSeconds {
		if uint64(seconds) == d.ToastSeconds {
			m.Toast = i
		}
	}
	if d.MessageDisplay != nil && *d.MessageDisplay == "compact" {
		m.MessageDisplay = 1
	}
	if d.MessageSendMode != nil && *d.MessageSendMode == "enter_queue" {
		m.MessageSendMode = 1
	}
	if d.SessionOrder != nil {
		m.SessionOrder = int(sidebar.SortOf(*d.SessionOrder))
	}
	if d.MessageTextSize != nil {
		m.TextSize = float64(*d.MessageTextSize)
	}
	m.FontSize, m.Font, m.PasteProtection = float64(d.Terminal.FontSize), d.Terminal.FontFamily, d.Terminal.PasteProtection
	a.Theme = d.Appearance.Package
	if a.Theme == "builtin" {
		a.Theme = ""
	}
	a.ColorScheme = ""
	if d.ColorScheme != nil && theme.ValidColorScheme(*d.ColorScheme) {
		a.ColorScheme = *d.ColorScheme
	}
	a.CustomBackground = d.Background()
	r.lastCustomBackground = a.CustomBackground
	switch d.Appearance.Mode {
	case "light":
		a.Mode = theme.Light
	case "dark":
		a.Mode = theme.Dark
	default:
		a.Mode = theme.System
	}
	if d.ThemeEffects != nil {
		a.Effects = *d.ThemeEffects
	} else {
		a.Effects = true
	}
	m.ViewZoom = 0
	if d.ViewZoom != nil {
		m.ViewZoom = max(0, slices.Index(preferences.ViewZoomLevels, *d.ViewZoom))
	}
	a.Surfaces = d.Materials()
	a.LongTaskMode = d.LongTaskMode
	a.Messages.WelcomeCompact = d.WelcomeCompact != nil && *d.WelcomeCompact
	r.lastMaterials = [3]float32{a.Surfaces.Main, a.Surfaces.Sidebar, a.Surfaces.Blur}
	m.Keys.SetOverrides(nil)
	if d.Shortcuts != nil {
		m.Keys.SetOverrides(*d.Shortcuts)
	}
	order, pins := []string(nil), map[string]bool(nil)
	if d.FeatureOrder != nil {
		order = *d.FeatureOrder
	}
	if d.FeaturePins != nil {
		pins = *d.FeaturePins
	}
	a.SetFeaturePreferences(order, pins)
	if d.WelcomeSeen != nil {
		a.SetWelcome(*d.WelcomeSeen)
	}
	r.lastFeatureOrder, r.lastFeaturePins = a.FeaturePreferences()
	r.lastFeatureVersion, r.featurePrefsSynced = a.FeaturePreferencesVersion(), true
	r.lastKeys = m.Keys.Overrides()
	r.lastKeysVersion, r.keysSynced = m.Keys.Version(), true
	r.lastPreferences = protocol.Clone(d)
}

func encoded(v any) string { b, _ := json.Marshal(v); return string(b) }
func setChoice[T comparable](field **T, value, fallback T) {
	if *field != nil && **field == value || *field == nil && value == fallback {
		return
	}
	next := value
	*field = &next
}

// savePreferences captures edits on the UI thread and writes one immutable JSON
// snapshot off-thread. Failed bytes are not silently retried every frame.
func (r *Runtime) savePreferences() {
	r.rememberDraftComposers()
	a, m := r.App, r.App.Settings.Model
	d := &r.Preferences.Data
	d.Notifications, d.SidebarMetrics = m.Notify, m.SidebarMetrics
	if m.Toast >= 0 && m.Toast < len(settings.ToastSeconds) {
		d.ToastSeconds = uint64(settings.ToastSeconds[m.Toast])
	}
	if m.Language >= 0 && m.Language < len(preferences.Languages) {
		setChoice(&d.Language, preferences.Languages[m.Language], "system")
	}
	setChoice(&d.MessageDisplay, [2]string{"detailed", "compact"}[min(max(m.MessageDisplay, 0), 1)], "detailed")
	setChoice(&d.MessageSendMode, [2]string{"tab_queue", "enter_queue"}[min(max(m.MessageSendMode, 0), 1)], "tab_queue")
	// The sidebar orders its rows by the choice; a profile that never chose
	// keeps none, which is updated.
	setChoice(&d.SessionOrder, sidebar.Sort(m.SessionOrder).Preference(), sidebar.SortUpdated.Preference())
	setChoice(&d.MessageTextSize, uint8(m.TextSize), uint8(settings.DefaultTextSize))
	if language := preferences.DictationLanguages[min(max(m.SpeechLanguage, 0), 2)]; language != d.DictationLanguage() {
		if d.Dictation == nil {
			d.Dictation = &preferences.Dictation{}
		}
		d.Dictation.Language = language
	}
	// A profile that never chose keeps none and follows the running build,
	// until About shows the channel: what was seen there stays.
	currentVersion := link.CurrentProductVersion()
	if r.initialChannelVersion != currentVersion {
		r.initialChannel = updateChannels[updater.InitialChannel(currentVersion)]
		r.initialChannelVersion = currentVersion
	}
	initial := r.initialChannel
	if a.Page == shell.SettingsPage && a.Settings.Section == settings.About {
		initial = ""
	}
	setChoice(&d.UpdateChannel, updateChannels[min(max(m.Channel, 0), 1)], initial)
	if !slices.Equal(d.UpdateMirrors, m.Updater.Mirrors) {
		d.UpdateMirrors = slices.Clone(m.Updater.Mirrors)
	}
	d.Terminal.FontSize, d.Terminal.FontFamily, d.Terminal.PasteProtection = uint8(m.FontSize), m.Font, m.PasteProtection
	packageID := a.Theme
	if packageID == "" {
		packageID = "builtin"
	}
	d.Appearance = preferences.Selection{Package: packageID, Mode: [3]string{"system", "light", "dark"}[min(max(int(a.Mode), 0), 2)]}
	setChoice(&d.ColorScheme, a.ColorScheme, "")
	if bg := a.CustomBackground.Normalized(); bg != r.lastCustomBackground {
		if bg.File == "" && bg == theme.DefaultCustomBackground {
			d.CustomBackground = nil
		} else {
			autoDim := bg.AutoDim
			dim := bg.Dim * 100
			opacity := bg.Opacity * 100
			d.CustomBackground = &preferences.CustomBackground{
				File:    bg.File,
				AutoDim: &autoDim,
				Dim:     &dim,
				Opacity: &opacity,
			}
		}
		r.lastCustomBackground = bg
	}
	setChoice(&d.ThemeEffects, a.Effects, true)
	setChoice(&d.WelcomeSeen, a.Welcome.Seen, true)
	d.LongTaskMode = a.LongTaskMode
	setChoice(&d.WelcomeCompact, a.Messages.WelcomeCompact, false)
	// Every window of the profile shows the interface size last chosen in
	// one of them.
	levels := preferences.ViewZoomLevels
	setChoice(&d.ViewZoom, levels[min(max(m.ViewZoom, 0), len(levels)-1)], levels[0])
	now := [3]float32{a.Surfaces.Main, a.Surfaces.Sidebar, a.Surfaces.Blur}
	if now != r.lastMaterials {
		if d.Surfaces == nil {
			d.Surfaces = &preferences.Surfaces{Main: now[0] * 100}
		}
		if now[0] != r.lastMaterials[0] {
			d.Surfaces.Main = now[0] * 100
		}
		if now[1] != r.lastMaterials[1] {
			value := now[1] * 100
			d.Surfaces.Sidebar = &value
		}
		if now[2] != r.lastMaterials[2] {
			value := now[2] * 100
			d.Surfaces.Blur = &value
		}
		r.lastMaterials = now
	}
	if version := a.FeaturePreferencesVersion(); !r.featurePrefsSynced || version != r.lastFeatureVersion {
		order, pins := a.FeaturePreferences()
		if !slices.Equal(order, r.lastFeatureOrder) || !maps.Equal(pins, r.lastFeaturePins) {
			d.FeatureOrder = &order
			d.FeaturePins = &pins
			r.lastFeatureOrder, r.lastFeaturePins = slices.Clone(order), maps.Clone(pins)
		}
		r.lastFeatureVersion, r.featurePrefsSynced = version, true
	}
	if version := m.Keys.Version(); !r.keysSynced || version != r.lastKeysVersion {
		if keys := m.Keys.Overrides(); !maps.Equal(keys, r.lastKeys) {
			all := map[string]string{}
			if d.Shortcuts != nil {
				all = maps.Clone(*d.Shortcuts)
			}
			for _, s := range settings.Registry {
				delete(all, s.ID)
				if value, ok := keys[s.ID]; ok {
					all[s.ID] = value
				}
			}
			d.Shortcuts = &all
			r.lastKeys = keys
		}
		r.lastKeysVersion, r.keysSynced = version, true
	}
	if preferences.EqualData(d, &r.lastPreferences) {
		return
	}
	bytes, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return
	}
	r.lastPreferences = protocol.Clone(*d)
	if !r.Preferences.Readable {
		return
	}
	if err = d.Validate(); err != nil {
		r.enqueue(func(c *ui.Context) { kit.Fail(c, kit.Failed, "preferences_save_failed", err) })
		return
	}
	version := r.Preferences.Changed()
	r.prefsRevision = version
	if r.preferencesChanged != nil {
		r.preferencesChanged()
	}
	r.async(func() {
		err := r.Preferences.WriteSnapshot(version, bytes)
		r.enqueue(func(c *ui.Context) {
			if err != nil {
				kit.Fail(c, kit.Failed, "preferences_save_failed", err)
			}
		})
	})
}
