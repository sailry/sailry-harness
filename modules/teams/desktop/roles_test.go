package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Installed Bots, including older defaults, remain editable and removable.
func TestPresetRolesEditable(t *testing.T) {
	en := func(key string) string { return testCatalog.In("en", key) }
	state := settings.New()
	state.SetNativePages([]settings.NativePage{Page()})
	state.Open(settings.Teams)
	m := pageFor(state.Model)
	m.tab = tabBots
	tt := ui.NewTesterWith(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		settings.Page(c, state, nil, settings.Look{})
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	settle()
	var menus []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleMenuButton && a.Name == en("more") {
			menus = append(menus, a.Bounds)
			if a.Disabled {
				t.Errorf("a row menu at %v is disabled", a.Bounds)
			}
		}
	}
	if len(menus) != len(m.Roles) {
		t.Fatalf("%d overflow menus for %d roles", len(menus), len(m.Roles))
	}
	tt.ClickAt(menus[0].X+menus[0].W/2, menus[0].Y+menus[0].H/2)
	settle()
	del, ok := tt.AccessByRole(ui.RoleMenuItem, en("settings_delete"))
	if !ok || del.Disabled {
		t.Fatalf("missing or disabled delete menu item: ok=%v disabled=%v", ok, del.Disabled)
	}
	tt.Key(0, ui.KeyEscape)
	settle()
	m.roleEdit = roleEditor{open: true, role: *m.role("explore")}
	settle()
	for _, a := range tt.AccessAll() {
		if (a.Name == en("settings_name") || a.Name == en("role_id")) && a.Disabled {
			t.Errorf("the preset role's %q is locked", a.Name)
		}
	}
}

func TestRolePresetSelection(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.roleEdit = roleEditor{open: true, role: viewmodel.Role{Model: "chosen/model", Effort: "high"}}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		roleDialog(c, m)
	}, 640, 1000, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	settle()
	var firstY, lastY float32
	selectPreset := func(i int) {
		t.Helper()
		pr := rolePresets[i]
		label := testCatalog.In("en", pr.label)
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("missing preset %s", label)
		}
		if i == 0 {
			firstY = button.Bounds.Y
		}
		lastY = button.Bounds.Y
		tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
		settle()
		role := m.roleEdit.role
		if role.Name != label || role.Description != testCatalog.In("en", pr.description) || role.Instructions != testCatalog.In("en", pr.prompt) || role.Model != "chosen/model" || role.Effort != "high" {
			t.Fatalf("preset %s did not populate its role or changed its model", pr.key)
		}
	}
	for i, key := range []string{"assistant", "engineer", "architect", "designer", "reviewer", "writer"} {
		selectPreset(i)
		wantReadOnly := key == "architect" || key == "reviewer"
		if m.roleEdit.role.ReadOnly != wantReadOnly {
			t.Fatalf("unexpected default permissions for %s: got %v, want %v", key, m.roleEdit.role.ReadOnly, wantReadOnly)
		}
		if m.roleEdit.role.Key != key {
			t.Fatalf("preset key = %s, want %s", m.roleEdit.role.Key, key)
		}
		if m.roleEdit.role.Avatar != rolePresets[i].avatar {
			t.Fatalf("preset avatar = %s, want %s", m.roleEdit.role.Avatar, rolePresets[i].avatar)
		}
	}
	if firstY >= lastY {
		t.Fatal("preset cards did not lay out across multiple rows")
	}
	toggle, ok := tt.AccessByRole(ui.RoleSwitch, testCatalog.In("en", "teams_read_only"))
	if !ok {
		t.Fatal("missing read-only switch")
	}
	// Last preset ("writer") is writable; toggling makes it read-only, and
	// picking another preset must not overwrite manual key, avatar or permission edits.
	tt.ClickAt(toggle.Bounds.X+toggle.Bounds.W/2, toggle.Bounds.Y+toggle.Bounds.H/2)
	settle()
	m.roleEdit.role.Key = "custom"
	m.roleEdit.role.Avatar = "ow-fox-orange"
	selectPreset(0)
	if m.roleEdit.role.Key != "custom" || !m.roleEdit.role.ReadOnly || m.roleEdit.role.Avatar != "ow-fox-orange" {
		t.Fatal("selecting another preset replaced the custom key, avatar or permissions")
	}

	existing := viewmodel.Role{ID: "legacy-docs", Key: "docs", Name: "Documentation", Instructions: "Keep project docs current"}
	m.Roles = append(m.Roles, existing)
	m.roleEdit = roleEditor{open: true, role: existing}
	settle()
	if _, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "role_preset_assistant")); ok {
		t.Fatal("saved role showed preset cards")
	}
	m.roleEdit.role.Name = "Project documentation"
	save, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "role_save"))
	if !ok {
		t.Fatal("missing save action")
	}
	tt.ClickAt(save.Bounds.X+save.Bounds.W/2, save.Bounds.Y+save.Bounds.H/2)
	settle()
	if got := m.role(existing.ID); got == nil || got.Key != existing.Key || got.Instructions != existing.Instructions || got.Name != "Project documentation" || m.roleEdit.open {
		t.Fatal("legacy documentation role did not save its edits")
	}
}

func TestEmptyRosterCanInstallTemplates(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Teams, m.Roles = nil, nil
	m.Live = true
	var installed []string
	m.TeamActions = &settings.TeamActions{InstallTeamTemplate: func(key string, done func(kit.Outcome)) {
		installed = append(installed, key)
		m.Teams = append(m.Teams, viewmodel.Team{ID: key, Key: key, Name: key})
		done(kit.Done)
	}}
	tt := ui.NewTesterWith(func(c *ui.Context) { i18n.Bind(c, testCatalog); m.render(c, true) }, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	click := func(role ui.Role, label string) {
		t.Helper()
		b, ok := tt.AccessByRole(role, label)
		if !ok {
			t.Fatalf("missing %q: %q", label, tt.Texts())
		}
		tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		settle()
	}
	m.tab = tabBots
	settle()
	if !tt.HasText("Your AI teammates") || tt.HasText("Default group") {
		t.Fatalf("empty Bots tab: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "New Bot"); !ok {
		t.Fatalf("missing New Bot on empty Bots tab")
	}
	m.tab = tabGroups
	settle()
	if !tt.HasText("No groups yet") || tt.HasText("Default group") {
		t.Fatalf("empty Groups tab: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "New group"); !ok {
		t.Fatalf("missing New group on empty Groups tab")
	}
	click(ui.RoleMenuButton, "Templates")
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, "Explore"); ok {
		t.Fatal("legacy Explore bot template still appears in Groups templates menu")
	}
	click(ui.RoleMenuItem, "Research group")
	if !slices.Equal(installed, []string{"research-squad"}) {
		t.Fatalf("installed templates: %+v", installed)
	}
}
