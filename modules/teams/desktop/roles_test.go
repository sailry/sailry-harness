package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestRoleRowChannelAndEffort(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.TeamChannels = []viewmodel.Channel{{ID: "cloud", Name: "Cloud", Enabled: true,
		Models: []viewmodel.ChannelModel{{ID: "model", Name: "Model A", Efforts: []string{"high"}}}}}
	m.Roles = []viewmodel.Role{{ID: "review", Name: "Reviewer", Model: "cloud/model", Effort: "high"}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		ui.Dynamic(func() { m.observe(); roleRows(c, m) })
	}, 720, 180)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	heading, titleOK := tt.AccessByRole(ui.RoleText, "Reviewer")
	title := heading.Bounds
	channel, channelOK := tt.Find("Cloud")
	model, modelOK := tt.Find("Model A")
	effort, effortOK := tt.Find("high")
	if !titleOK || !channelOK || !modelOK || !effortOK || channel.X < title.X+title.W ||
		channel.Y >= model.Y || model.Y != effort.Y || effort.X < model.X+model.W {
		t.Fatalf("title %v, channel %v, model %v, effort %v", title, channel, model, effort)
	}
	m.Roles[0].Effort = ""
	m.changed()
	tt.Frame()
	if !tt.HasText(testCatalog.In("en", "role_effort_inherit")) {
		t.Fatalf("missing automatic effort: %q", tt.Texts())
	}
	m.Roles[0].Model = ""
	m.changed()
	tt.Frame()
	if tt.HasText("Cloud") || !tt.HasText(testCatalog.In("en", "role_inherit")) {
		t.Fatalf("unconfigured model: %q", tt.Texts())
	}
}

// Installed Bots, including older defaults, remain editable and removable.
func TestPresetRolesEditable(t *testing.T) {
	en := func(key string) string { return testCatalog.In("en", key) }
	state := settings.New()
	state.SetNativePages([]settings.NativePage{Page()})
	state.Open(settings.Teams)
	m := pageFor(state.Model)
	m.tab = tabBots
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		settings.Page(c, state, nil, settings.Look{})
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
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
	tt.ClickAt(ui.Point{X: menus[0].X + menus[0].W/2, Y: menus[0].Y + menus[0].H/2})
	settle()
	del, ok := tt.AccessByRole(ui.RoleMenuItem, en("settings_delete"))
	if !ok || del.Disabled {
		t.Fatalf("missing or disabled delete menu item: ok=%v disabled=%v", ok, del.Disabled)
	}
	tt.Key(0, ui.KeyEscape)
	settle()
	m.roleEdit = roleEditor{open: true, role: *m.role("explore")}
	m.changed()
	settle()
	for _, a := range tt.AccessAll() {
		if (a.Name == en("settings_name") || a.Name == en("role_id")) && a.Disabled {
			t.Errorf("the preset role's %q is locked", a.Name)
		}
	}
}

func TestRoleDialogMarketBotsCTAAndPrivateSkills(t *testing.T) {
	m := pageFor(settings.New().Model)
	openedMarket := false
	m.TeamActions = &settings.TeamActions{
		OpenMarketBots: func() { openedMarket = true },
	}
	m.roleEdit = roleEditor{open: true, role: viewmodel.Role{Model: "chosen/model", Effort: "high"}}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		ui.Dynamic(func() { m.observe(); roleDialog(c, m) })
	}, 640, 1000, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	settle()

	// Hardcoded preset buttons must be gone; Market Bots CTA must be shown.
	if _, ok := tt.AccessByRole(ui.RoleButton, "Tech Architect"); ok {
		t.Fatal("new Bot dialog still renders hardcoded preset templates")
	}
	browse, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "role_browse_market"))
	if !ok {
		t.Fatal("missing Browse Bots in Market CTA in new Bot dialog")
	}
	tt.ClickAt(ui.Point{X: browse.Bounds.X + browse.Bounds.W/2, Y: browse.Bounds.Y + browse.Bounds.H/2})
	settle()
	if !openedMarket || m.roleEdit.open {
		t.Fatalf("Browse Bots CTA did not close dialog and open Market Bots: openedMarket=%v open=%v", openedMarket, m.roleEdit.open)
	}

	// Existing Bot with private skills displays them cleanly and saves edits.
	existing := viewmodel.Role{
		ID:           "legacy-docs",
		Key:          "docs",
		Name:         "Documentation",
		Instructions: "Keep project docs current",
		BotSkills:    []viewmodel.RoleSkillSummary{{ID: "doc-audit", Name: "Doc Audit", Description: "Verify documentation parity."}},
	}
	m.Roles = append(m.Roles, existing)
	m.roleEdit = roleEditor{open: true, role: existing}
	m.changed()
	settle()
	if !tt.HasText("Doc Audit") {
		t.Fatalf("existing Bot dialog did not render private skills: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "role_browse_market")); ok {
		t.Fatal("saved role should not show the new-Bot Market CTA")
	}
	m.roleEdit.role.Name = "Project documentation"
	save, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "role_save"))
	if !ok {
		t.Fatal("missing save action")
	}
	tt.ClickAt(ui.Point{X: save.Bounds.X + save.Bounds.W/2, Y: save.Bounds.Y + save.Bounds.H/2})
	settle()
	if got := m.role(existing.ID); got == nil || got.Key != existing.Key || got.Instructions != existing.Instructions || got.Name != "Project documentation" || m.roleEdit.open {
		t.Fatal("legacy documentation role did not save its edits")
	}
}

func TestEmptyRosterShowsCleanActionsWithoutGroupTemplates(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Teams, m.Roles = nil, nil
	m.Live = true
	tt := ui.NewTesterWith(func() { c := ui.Current(); i18n.Bind(c, testCatalog); m.render(c, true) }, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }

	m.tab = tabBots
	settle()
	if !tt.HasText("Your AI teammates") || tt.HasText("Default group") {
		t.Fatalf("empty Bots tab: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "New Bot"); !ok {
		t.Fatalf("missing New Bot on empty Bots tab")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, "Templates"); ok {
		t.Fatal("Bots tab should not render a Templates menu button")
	}

	m.tab = tabGroups
	m.changed()
	settle()
	if !tt.HasText("No groups yet") || tt.HasText("Default group") {
		t.Fatalf("empty Groups tab: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "New group"); !ok {
		t.Fatalf("missing New group on empty Groups tab")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, "Templates"); ok {
		t.Fatal("Groups tab should not render a Templates menu button")
	}
}

func TestRolePrivateSkillPickerBindings(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.roleEdit = roleEditor{open: true, role: viewmodel.Role{ID: "fixture", Name: "Writer"}}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		ui.Dynamic(func() { m.observe(); roleDialog(c, m) })
	}, 900, 1200, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if err := tt.Click(testCatalog.In("en", "bot_skill_add")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.botSkillInstall.open {
		t.Fatal("missing skill picker")
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, testCatalog.In("en", "search"))
	if !ok {
		t.Fatalf("missing skill search: %q", tt.Texts())
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("demo")
	tt.Frame()
	if m.botSkillInstall.query != "demo" {
		t.Fatal("skill search lost text")
	}
}
