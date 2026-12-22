package desktop

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMemoryScopeMenuDuringCatalogLoad(t *testing.T) {
	RegisterScope("project")
	t.Cleanup(resetRegistryForTest)
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	label := func(key string) string { return catalog.In("zh-CN", key) }
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Memory)
	m := &s.MemorySettings
	m.Loaded, m.Connected = true, true
	m.Projects = []settings.MemoryProjectOption{{ID: "atlas", Name: "Atlas"}, {ID: "orbit", Name: "Orbit"}}
	for i := range 21 {
		m.Entries = append(m.Entries, settings.MemoryEntryItem{ID: fmt.Sprint(i), Title: fmt.Sprintf("Entry %d", i), Kind: "user"})
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 1300, 950, ui.TesterOptions{})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("zh-CN")
	tt.Frame()
	trigger, ok := tt.AccessByRole(ui.RoleMenuButton, label("memory_scope"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(trigger.Bounds.Center())
	menuRow := func(name string) ui.AccessInfo {
		t.Helper()
		for _, row := range tt.AccessAll() {
			if row.Name == name && (row.Role == ui.RoleMenuItem || row.Role == ui.RoleMenuItemCheckBox) {
				return row
			}
		}
		t.Fatalf("missing menu item %q: %q", name, tt.Texts())
		return ui.AccessInfo{}
	}
	frame := func() {
		t.Helper()
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		menuRow(label("memory_all"))
		menuRow(label("memory_global"))
		menuRow("Atlas")
	}
	frame()
	before := len(tt.Remakes())
	for range 16 {
		frame()
	}
	for range 6 {
		m.Projects = slices.Clone(m.Projects)
		m.Entries = slices.Clone(m.Entries)
		s.Refresh()
		frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "memory/desktop/page.go") {
			t.Errorf("unchanged memory page remounted: %+v", r)
		}
	}
	// The open menu must survive both owner metadata arriving and a
	// catalog row gaining a new owner while a project is pressed.
	point := menuRow("Atlas").Bounds.Center()
	tt.Press(point, 0)
	m.Bots = []settings.MemoryBotOption{{ID: "reviewer", Name: "Reviewer"}}
	s.Refresh()
	frame()
	m.Entries[0].Bot = "former"
	s.Refresh()
	frame()
	var selected string
	s.MemoryActions = &settings.MemoryActions{Refresh: func() { selected = m.Scope }}
	tt.Release(point)
	tt.Frame()
	if selected != "atlas" {
		t.Fatalf("catalog update lost a press or retained stale actions: %q", selected)
	}
	s.Refresh()
	tt.Advance(250 * time.Millisecond)
	tt.ClickAt(trigger.Bounds.Center())
	frame()
	before = len(tt.Remakes())
	m.Projects = append(m.Projects, settings.MemoryProjectOption{ID: "mars", Name: "Mars"})
	s.Refresh()
	frame()
	for _, r := range tt.Remakes()[before:] {
		if strings.Contains(r.At, "memory/desktop/page.go") && r.Remade() {
			t.Fatalf("rebuilt unrelated catalog entries: %+v", r)
		}
	}
	tt.ClickAt(menuRow("Mars").Bounds.Center())
	tt.Frame()
	if selected != "mars" {
		t.Fatalf("picked scope %q, want mars", selected)
	}
	s.Refresh()
	tt.Advance(250 * time.Millisecond)
	m.Projects[2].Name = "Renamed Mars"
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Renamed Mars") {
		t.Fatal("stale selected project name")
	}
	m.Scope = "orbit"
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Orbit") || tt.HasText("Renamed Mars") {
		t.Fatal("stale external scope selection")
	}
	edit, ok := tt.AccessByRole(ui.RoleButton, label("settings_edit"))
	if !ok {
		t.Fatal("missing edit action")
	}
	tt.Press(edit.Bounds.Center(), 0)
	m.Entries[1].Title = "Updated"
	m.Entries[1].Project = "atlas"
	m.Projects[0].Name = "Renamed"
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Updated") || !tt.HasText("Renamed") {
		t.Fatal("missing updated entry or project label")
	}
	var loaded string
	s.MemoryActions = &settings.MemoryActions{LoadEntry: func(id string, done func(settings.MemoryEntryItem, string, string)) { loaded = id }}
	tt.Release(edit.Bounds.Center())
	tt.Frame()
	if loaded != "0" {
		t.Fatalf("editing a sibling row interrupted the first entry's press: %q", loaded)
	}
}

func TestMemoryBotMenuDuringOwnerLoad(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Memory)
	m := &s.MemorySettings
	m.Loaded, m.Connected, m.Bot = true, true, "first"
	m.Bots = []settings.MemoryBotOption{{ID: "first", Name: "First"}}
	m.Entries = []settings.MemoryEntryItem{{ID: "row", Title: "Initial", Kind: "user"}}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 1300, 950, ui.TesterOptions{})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	trigger, ok := tt.AccessByRole(ui.RoleMenuButton, "Bot")
	if !ok {
		t.Fatal(tt.Texts())
	}
	at := trigger.Bounds.Center()
	tt.Press(at, 0)
	m.Bots[0].Name = "Updated"
	m.Bots = append(m.Bots, settings.MemoryBotOption{ID: "second", Name: "Second"})
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Updated") || tt.HasText("First") {
		t.Fatal("stale selected Bot label")
	}
	tt.Release(at)
	tt.Advance(250 * time.Millisecond)
	item := func(name string) ui.Point {
		t.Helper()
		for _, row := range tt.AccessAll() {
			if row.Name == name && (row.Role == ui.RoleMenuItem || row.Role == ui.RoleMenuItemCheckBox) {
				return row.Bounds.Center()
			}
		}
		t.Fatalf("missing %q in Bot menu: %q", name, tt.Texts())
		return ui.Point{}
	}
	point := item("All Bots")
	tt.Press(point, 0)
	m.Entries[0].Bot = "former"
	s.Refresh()
	tt.Frame()
	item("Bot deleted (former)")
	var selected string
	s.MemoryActions = &settings.MemoryActions{Refresh: func() { selected = "owner=" + m.Bot }}
	tt.Release(point)
	tt.Advance(250 * time.Millisecond)
	if selected != "owner=" {
		t.Fatalf("lost owner reset during catalog load: %q", selected)
	}
	s.Refresh()
	tt.Frame()
	tt.ClickAt(at)
	tt.Advance(250 * time.Millisecond)
	point = item("Second")
	tt.Press(point, 0)
	// Neither a changed avatar nor a duplicate reference to a missing
	// owner changes the filter's list of names.
	m.Bots[0].Avatar = "changed"
	m.Entries = append(m.Entries, settings.MemoryEntryItem{ID: "other", Title: "Another", Kind: "user", Bot: "former"})
	s.Refresh()
	tt.Frame()
	tt.Release(point)
	tt.Frame()
	if selected != "owner=second" {
		t.Fatalf("lost Bot press during unrelated update: %q", selected)
	}
	s.Refresh()
	tt.Advance(250 * time.Millisecond)
	m.Bot = "former"
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Bot deleted (former)") {
		t.Fatal("stale external Bot selection")
	}
	m.Bots = append(m.Bots, settings.MemoryBotOption{ID: "former", Name: "Restored"})
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Restored") || tt.HasText("Bot deleted (former)") {
		t.Fatal("selected Bot label did not follow owner recovery")
	}
}
