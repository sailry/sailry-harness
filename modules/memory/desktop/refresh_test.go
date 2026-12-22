package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMemoryControlsKeepPressAcrossSettingsUpdates(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Memory)
	m := &s.MemorySettings
	m.Loaded, m.Connected = true, true
	m.Entries = []settings.MemoryEntryItem{{ID: "entry", Revision: 2, Title: "Initial", Kind: "user"}}
	s.MemoryActions = &settings.MemoryActions{SaveConfig: func() { t.Error("outdated save") }}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 1150, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, catalog.In("en", "memory_enabled"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	saved := false
	tt.Press(sw.Bounds.Center(), 0)
	s.MemoryActions = &settings.MemoryActions{SaveConfig: func() { saved = true }}
	m.Entries[0].Title = "Current"
	s.Refresh()
	tt.Frame()
	tt.Release(sw.Bounds.Center())
	tt.Frame()
	if !saved || !m.Config.Draft.Enabled || !tt.HasText("Current") {
		t.Fatalf("catalog update lost a configuration press: save=%v, enabled=%v, texts=%q", saved, m.Config.Draft.Enabled, tt.Texts())
	}
	tt.Frame()
	edit, ok := tt.AccessByRole(ui.RoleButton, catalog.In("en", "settings_edit"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Press(edit.Bounds.Center(), 0)
	loaded := ""
	s.MemoryActions = &settings.MemoryActions{LoadEntry: func(id string, done func(settings.MemoryEntryItem, string, string)) { loaded = id }}
	m.Entries = slices.Clone(m.Entries)
	m.Config.Pending = true
	s.Refresh()
	tt.Frame()
	tt.Release(edit.Bounds.Center())
	tt.Frame()
	if loaded != "entry" {
		t.Fatal("configuration update lost the entry press or retained stale callbacks")
	}
}
