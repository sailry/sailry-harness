package desktop

import (
	"slices"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func TestDesktopMemoryRegistryDefaultsAndConcurrency(t *testing.T) {
	resetRegistryForTest()
	t.Cleanup(resetRegistryForTest)

	if got := RegisteredKinds(); !slices.Equal(got, []string{"user", "feedback", "reference"}) {
		t.Fatalf("default kinds = %v", got)
	}
	if got := RegisteredScopes(); !slices.Equal(got, []string{"global", "bot"}) {
		t.Fatalf("default scopes = %v", got)
	}
	if IsKindRegistered("project") || IsScopeRegistered("project") {
		t.Fatal("project kind/scope should not be registered by default")
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RegisterKind("project")
			RegisterScope("project")
			_ = RegisteredKinds()
			_ = RegisteredScopes()
		}()
	}
	wg.Wait()

	if !IsKindRegistered("project") || !IsScopeRegistered("project") {
		t.Fatal("project kind/scope not registered")
	}
}

func TestDesktopMemoryUIHidesProjectKindAndScopeWhenUnregistered(t *testing.T) {
	resetRegistryForTest()
	t.Cleanup(resetRegistryForTest)

	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	en := func(key string) string { return catalog.In("en", key) }

	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Memory)
	s.MemorySettings = settings.MemorySettingsState{
		Loaded:    true,
		Connected: true,
		View:      "active",
		Scope:     "all",
		Entries: []settings.MemoryEntryItem{
			// Existing stored project memory must render gracefully even when unregistered.
			{ID: "legacy-proj", Revision: 1, Title: "Legacy project note", Kind: "project", Project: "proj-1"},
		},
	}

	view := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.BindAssembly(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 1100, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})

	t.Cleanup(view.Close)
	view.SetLocale("en")
	view.Frame()

	// Scope filter dropdown should be hidden when "project" scope is unregistered.
	if _, ok := view.AccessByRole(ui.RoleMenuButton, en("memory_scope")); ok {
		t.Fatal("memory scope filter should be hidden when project scope is not registered")
	}
	// Bot filter should remain visible.
	if _, ok := view.AccessByRole(ui.RoleMenuButton, en("memory_bot")); !ok {
		t.Fatal("memory bot filter should be visible")
	}
	// Existing stored project memory renders gracefully in the catalog.
	if _, ok := view.Find("Legacy project note"); !ok {
		t.Fatalf("stored project memory did not render: %q", view.Texts())
	}

	// Open the create dialog and verify "project" kind tab and project owner field are hidden.
	createBtn, ok := view.AccessByRole(ui.RoleButton, en("memory_create"))
	if !ok {
		t.Fatalf("missing create button: %q", view.Texts())
	}
	view.ClickAt(ui.Point{X: createBtn.Bounds.X + createBtn.Bounds.W/2, Y: createBtn.Bounds.Y + createBtn.Bounds.H/2})
	view.Frame()

	if sites := view.Untracked(); len(sites) != 0 {
		t.Fatalf("untracked reads opening the memory editor: %v", sites)
	}
	hasKindOption := func(label string) bool {
		for _, item := range view.AccessAll() {
			if item.Name == label && (item.Role == ui.RoleRadio || item.Role == ui.RoleTab || item.Role == ui.RoleButton) {
				return true
			}
		}
		return false
	}

	if _, ok := view.AccessByRole(ui.RoleMenuButton, en("memory_project")); ok {
		t.Fatal("project owner field should be hidden in new draft when project scope is unregistered")
	}
	if !hasKindOption(en("memory_user")) || !hasKindOption(en("memory_feedback")) || !hasKindOption(en("memory_reference")) {
		t.Fatalf("built-in kind options missing from new draft: %q", view.Texts())
	}
	if hasKindOption(en("memory_project")) {
		t.Fatalf("project kind option should not appear in new draft when unregistered: %q", view.Texts())
	}

	// Now register "project" kind & scope and verify both toolbar scope filter and editor project kind/field appear.
	RegisterKind("project")
	RegisterScope("project")
	s.Refresh()
	view.Frame()

	if _, ok := view.AccessByRole(ui.RoleMenuButton, en("memory_project")); !ok {
		t.Fatal("project owner field should appear when project scope is registered")
	}
	if !hasKindOption(en("memory_project")) {
		t.Fatal("project kind option should appear when project kind is registered")
	}

	// Close dialog and check toolbar scope filter is now visible.
	cancelBtn, ok := view.AccessByRole(ui.RoleButton, en("settings_cancel"))
	if !ok {
		t.Fatalf("missing cancel button: %q", view.Texts())
	}
	view.ClickAt(ui.Point{X: cancelBtn.Bounds.X + cancelBtn.Bounds.W/2, Y: cancelBtn.Bounds.Y + cancelBtn.Bounds.H/2})
	view.Frame()

	if _, ok := view.AccessByRole(ui.RoleMenuButton, en("memory_scope")); !ok {
		t.Fatal("memory scope filter should be visible when project scope is registered")
	}
}
