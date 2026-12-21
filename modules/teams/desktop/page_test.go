package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

var testCatalog = i18n.New(Locales)

// Team and role checks.
func TestTeams(t *testing.T) {
	m := pageFor(settings.New().Model)
	if got := m.saveTeam(viewmodel.Team{Name: " "}); got != "team_invalid" {
		t.Errorf("blank team: %q", got)
	}
	if got := m.saveTeam(viewmodel.Team{Name: "study"}); got != "team_name_taken" {
		t.Errorf("taken name: %q", got)
	}
	n := len(m.Teams)
	if got := m.saveTeam(viewmodel.Team{Name: "Docs"}); got != "" || len(m.Teams) != n+1 {
		t.Errorf("new team: %q", got)
	}
	if got := m.saveRole(viewmodel.Role{Name: "X", Key: "Bad Key"}); got != "teams_role_invalid" {
		t.Errorf("bad key: %q", got)
	}
	if got := m.saveRole(viewmodel.Role{Name: "X", Key: "tester"}); got != "role_duplicate" {
		t.Errorf("duplicate key: %q", got)
	}
	// A model's features each have a select after the effort: Auto follows,
	// Off sets none, an option sets it; another model starts from Auto.
	t.Run("model features", func(t *testing.T) {
		m := pageFor(settings.New().Model)
		var ch *viewmodel.Channel
		for i := range m.TeamChannels {
			if m.TeamChannels[i].Enabled && len(m.TeamChannels[i].Models) > 1 {
				ch = &m.TeamChannels[i]
				break
			}
		}
		if ch == nil {
			t.Fatal("the preview has no enabled channel with two models")
		}
		ch.Models[0].Features = []viewmodel.ModelFeature{{ID: "speed", Name: "Speed", Options: []viewmodel.FeatureOption{{ID: "fast", Name: "fast"}}}}
		m.SetTeamChannels(m.TeamChannels)
		model, effort := ch.ID+"/"+ch.Models[0].ID, ""
		var features map[string]string
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			i18n.Bind(c, testCatalog)
			modelField(c, m, "model", "Model", "role_inherit", &model, &effort, &features)
		}, 900, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		tt.SetLocale("en")
		openModel := func() {
			t.Helper()
			tt.Frame()
			trigger, ok := tt.AccessByRole(ui.RoleButton, "Model")
			if !ok {
				t.Fatalf("no Model trigger button: %q", tt.Texts())
			}
			tt.ClickAt(ui.Point{X: trigger.Bounds.X + trigger.Bounds.W/2, Y: trigger.Bounds.Y + trigger.Bounds.H/2})
			tt.Frame()
			tt.Advance(time.Second)
		}
		fastPrefix := testCatalog.In("en", "composer_feature_fast") + " · "
		fastOn := fastPrefix + testCatalog.In("en", "composer_feature_fast")
		fastOff := fastPrefix + testCatalog.In("en", "composer_feature_off")
		speedBolt := func() *ui.AccessInfo {
			t.Helper()
			tt.Frame()
			for _, x := range tt.AccessAll() {
				if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, fastPrefix) {
					cp := x
					return &cp
				}
			}
			return nil
		}
		clickBolt := func(wantName string) {
			t.Helper()
			bolt := speedBolt()
			if bolt == nil || bolt.Name != wantName {
				t.Fatalf("speed bolt = %+v, want %q: %q", bolt, wantName, tt.Texts())
			}
			tt.ClickAt(ui.Point{X: bolt.Bounds.X + bolt.Bounds.W/2, Y: bolt.Bounds.Y + bolt.Bounds.H/2})
			tt.Frame()
			tt.Advance(time.Second)
		}
		openModel()
		// Toggle Fast on via the inline speed bolt.
		clickBolt(fastOff)
		if features["speed"] != "fast" {
			t.Fatalf("Fast set %v", features)
		}
		// Close and reopen to confirm the Fast selection persists.
		openModel()
		openModel()
		if bolt := speedBolt(); bolt == nil || bolt.Name != fastOn || !bolt.Selected {
			t.Fatalf("reopened speed bolt = %+v, want selected %q", bolt, fastOn)
		}
		// Toggle Fast back off.
		clickBolt(fastOn)
		if features == nil || len(features) != 0 {
			t.Fatalf("Off set %v", features)
		}
		// Close popover, switch to a model without speed features, reopen and ensure
		// that model's row has no speed bolt and Fast is not shown as active.
		openModel()
		features = map[string]string{"speed": "fast"}
		model = ch.ID + "/" + ch.Models[1].ID
		m.changed()
		openModel()
		otherRow, ok := tt.AccessByRole(ui.RoleListItem, ch.Models[1].Name)
		if !ok {
			t.Fatalf("missing option %q: %q", ch.Models[1].Name, tt.Texts())
		}
		for _, x := range tt.AccessAll() {
			if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, fastPrefix) {
				if x.Selected {
					t.Errorf("a model without features shows active speed bolt %q", x.Name)
				}
				if x.Bounds.Y >= otherRow.Bounds.Y && x.Bounds.Y < otherRow.Bounds.Y+otherRow.Bounds.H {
					t.Errorf("a model without features offers speed bolt %q on its own row", x.Name)
				}
			}
		}
	})
	// A team's deletion closes the editor it was deleted from, not one
	// opened since for another team.
	t.Run("late removal", func(t *testing.T) {
		m := pageFor(settings.New().Model)
		m.Live = true
		var done func(kit.Outcome)
		m.TeamActions = &settings.TeamActions{RemoveTeam: func(_ viewmodel.Team, completed func(kit.Outcome)) { done = completed }}
		removed, other := m.Teams[0], m.Teams[1]
		m.teamEdit, m.teamRemoving = teamEditor{open: true, team: removed}, removed.ID
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			i18n.Bind(c, testCatalog)
			m.render(c, true)
		}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		tt.SetLocale("en")
		tt.Frame()
		tt.Advance(time.Second)
		var confirms []ui.Rect
		for _, x := range tt.AccessAll() {
			if x.Role == ui.RoleButton && x.Name == testCatalog.In("en", "settings_delete") {
				confirms = append(confirms, x.Bounds)
			}
		}
		if len(confirms) == 0 {
			t.Fatalf("no confirmation: %q", tt.Texts())
		}
		at := confirms[len(confirms)-1]
		tt.ClickAt(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
		tt.Frame()
		if done == nil {
			t.Fatal("the confirmation removed nothing")
		}
		if m.teamDeleting != removed.ID || !m.teamEdit.pending {
			t.Fatalf("in-flight deletion did not mark busy state: deleting=%q pending=%v", m.teamDeleting, m.teamEdit.pending)
		}
		m.teamEdit, m.teamRemoving = teamEditor{open: true, team: other}, other.ID
		if done(kit.Done); !m.teamEdit.open || m.teamRemoving != other.ID {
			t.Errorf("another team's editor %v, confirmation %q", m.teamEdit.open, m.teamRemoving)
		}
		if m.team(removed.ID) != nil {
			t.Errorf("deleted team %q remained in list after kit.Done", removed.ID)
		}
		m.teamEdit = teamEditor{open: true, team: removed}
		if done(kit.Done); m.teamEdit.open {
			t.Error("the deleted team's editor stayed open")
		}
		m.tab = tabGroups
		m.CloseDialogs()
		if m.tab != tabGroups || m.teamRemoving != "" {
			t.Errorf("switching Nodes changed the tab to %d or left %q open", m.tab, m.teamRemoving)
		}
		m.Teams = append(m.Teams, removed)
		m.teamEdit, m.teamRemoving = teamEditor{open: true, team: removed}, removed.ID
		if done(kit.Done); !m.teamEdit.open || m.teamRemoving != removed.ID || m.team(removed.ID) == nil {
			t.Errorf("old Node's removal affected the new Node's editor %v, confirmation %q", m.teamEdit.open, m.teamRemoving)
		}
	})
}

func TestTabsOrderNoDefaultGroupAndOverflowMenu(t *testing.T) {
	en := func(key string) string { return testCatalog.In("en", key) }
	m := pageFor(settings.New().Model)
	m.tab = tabGroups
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		m.render(c, true)
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	settle()
	if tt.HasText(en("team_builtin")) || tt.HasText(en("team_default_description")) {
		t.Fatalf("built-in default group should not be shown: %q", tt.Texts())
	}
	var menus []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleMenuButton && a.Name == en("more") {
			menus = append(menus, a.Bounds)
		}
	}
	if len(menus) != len(m.Teams) {
		t.Fatalf("%d overflow menus for %d groups", len(menus), len(m.Teams))
	}
	tt.ClickAt(ui.Point{X: menus[0].X + menus[0].W/2, Y: menus[0].Y + menus[0].H/2})
	settle()
	for _, key := range []string{"settings_edit", "team_duplicate", "team_delete"} {
		if _, ok := tt.AccessByRole(ui.RoleMenuItem, en(key)); !ok {
			t.Fatalf("missing group overflow menu item %q: %q", key, tt.Texts())
		}
	}
}

func TestDefaultMemberRowIsStatic(t *testing.T) {
	m := pageFor(settings.New().Model)
	role := m.Roles[0]
	m.teamEdit = teamEditor{open: true, def: true, team: viewmodel.Team{Name: "Default", Members: []string{role.ID}}}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		ui.Dynamic(func() { teamDialog(c, m) })
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Advance(time.Second)
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleButton && x.Name == role.Name {
			t.Errorf("the Default team's member row is a button: %+v", x)
		}
	}
	box, ok := tt.Find(role.Name)
	if !ok {
		t.Fatalf("no member row: %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: 2, Y: 890})
	tt.Frame()
	px := func(x, y float32) [4]uint8 {
		c := tt.Image().RGBAAt(int(x), int(y))
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	idle := px(box.X+box.W+40, box.Y+box.H/2)
	tt.MoveTo(ui.Point{X: box.X + box.W + 40, Y: box.Y + box.H/2})
	tt.Frame()
	tt.Advance(time.Second)
	if got := px(box.X+box.W+40, box.Y+box.H/2); got != idle {
		t.Errorf("a member row with no action changed under the pointer: idle=%v hovered=%v", idle, got)
	}
}

func TestRosterEditorDestinationsUseTheSettingsCatalog(t *testing.T) {
	m := &settings.Model{Roles: []viewmodel.Role{{ID: "r", Name: "Reviewer"}}, Teams: []viewmodel.Team{{ID: "s", Name: "Delivery"}}}
	page := pageFor(m)
	open := Page().OpenEditor
	if !open(m, "bot", "r") || page.roleEdit.role.ID != "r" || !open(m, "squad", "s") || page.teamEdit.team.ID != "s" || !open(m, "group", "s") || page.teamEdit.team.ID != "s" {
		t.Fatal("saved editor destinations")
	}
	if !open(m, "bot", "") || page.roleEdit.role.ID != "" || !open(m, "squad", "") || page.teamEdit.team.ID != "" || !open(m, "group", "") || page.teamEdit.team.ID != "" || page.teamEdit.team.DraftID == "" {
		t.Fatal("new editor destinations")
	}
	if !open(m, "templates", "") || !page.openTemplates {
		t.Fatal("library editor destinations")
	}
	if !open(m, "delete-bot", "r") || page.roleRemoving != "r" {
		t.Fatal("delete-bot destination did not open confirmation")
	}
	if !open(m, "delete-group", "s") || page.teamRemoving != "s" || page.roleRemoving != "" {
		t.Fatal("delete-group destination did not open confirmation")
	}
	if open(m, "delete-bot", "") || open(m, "delete-group", "") {
		t.Fatal("delete destination opened without an ID")
	}
	if open(m, "bot", "other") || open(m, "squad", "r") || open(m, "memory", "") || open(m, "memory", "r") {
		t.Fatal("unknown catalog identity opened")
	}
}

func TestSquadConfigurationLabelsIdentifyTheSquad(t *testing.T) {
	for lang, term := range map[string]string{"en": "group", "zh-CN": "群组", "zh-TW": "群組", "de": "gruppen", "es": "grupo", "fr": "groupe", "ja": "グループ", "ko": "그룹", "ru": "группы", "pt-BR": "grupo"} {
		for _, key := range []string{"team_lead_model"} {
			if label := testCatalog.In(lang, key); !strings.Contains(strings.ToLower(label), term) {
				t.Errorf("%s %s: %q", lang, key, label)
			}
		}
	}
}

func TestRosterEditorReusesTheRequestedDraftAndReplacesOtherDialogs(t *testing.T) {
	m := pageFor(settings.NewLive().Model)
	m.Roles = []viewmodel.Role{{ID: "bot", Name: "Bot"}}
	m.Teams = []viewmodel.Team{{ID: "squad", Name: "Squad", Members: []string{"bot"}}}
	if !m.openRosterEditor("bot", "bot") {
		t.Fatal("the saved Bot did not open")
	}
	draft := m.editors
	m.roleEdit.role.Name = "Unfinished name"
	if !m.openRosterEditor("bot", "bot") || m.openRosterEditor("squad", "absent") ||
		m.editors != draft || m.roleEdit.role.Name != "Unfinished name" {
		t.Fatal("a duplicate or rejected open replaced the draft")
	}
	m.roleRemoving = "bot"
	if !m.openRosterEditor("squad", "squad") || m.editors == draft || m.roleEdit.open || m.roleRemoving != "" || !m.teamEdit.open {
		t.Fatal("opening the squad left the previous editor or confirmation attached")
	}
	m.teamEdit.team.Members[0] = "draft-member"
	if m.Teams[0].Members[0] != "bot" {
		t.Fatal("editing a squad member changed the underlying roster")
	}
	m.teamRemoving = "squad"
	if !m.openRosterEditor("bot", "") || m.teamEdit.open || m.teamRemoving != "" || !m.roleEdit.open {
		t.Fatal("creating a Bot retained the squad dialog")
	}
	if !m.openRosterEditor("templates", "") || m.roleEdit.open || !m.openTemplates {
		t.Fatal("opening the template chooser retained the Bot draft")
	}
}

func TestGroupEditorLeadSelectionAndSeededModel(t *testing.T) {
	m := pageFor(settings.New().Model)
	if len(m.Roles) < 2 {
		t.Fatal("expected at least two preview roles")
	}
	r1, r2 := m.Roles[0], m.Roles[1]
	m.Teams = append(m.Teams, viewmodel.Team{
		ID:           "legacy-group",
		Name:         "Legacy",
		Lead:         "ch/model-a",
		Effort:       "high",
		Members:      []string{r1.ID, r2.ID},
		MemberModels: map[string]viewmodel.TeamMemberModel{},
	})
	if !m.openRosterEditor("group", "legacy-group") || !m.teamEdit.open {
		t.Fatal("failed to open group editor")
	}
	m.teamEdit.team.GroupLead = r1.ID
	seedGroupLeadModel(&m.teamEdit)
	if got := m.teamEdit.team.MemberModels[r1.ID].Model; got != "ch/model-a" {
		t.Fatalf("expected seeded lead model ch/model-a, got %q", got)
	}
	// Removing the coordinator clears GroupLead and its member model override.
	removeSquadMember(&m.teamEdit.team, 0)
	if m.teamEdit.team.GroupLead != "" || len(m.teamEdit.team.MemberModels) != 0 {
		t.Fatalf("removing coordinator left lead=%q models=%v", m.teamEdit.team.GroupLead, m.teamEdit.team.MemberModels)
	}
	// Group mode requires a coordinator when 2+ members exist, and auto-assigns when 1 member remains.
	m.teamEdit = teamEditor{
		open: true,
		team: viewmodel.Team{
			DraftID: "01020304-0506-4708-890a-0b0c0d0e0f10",
			Name:    "Duplicate Allowed",
			Members: []string{r1.ID, r2.ID},
		},
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		ui.Dynamic(func() { teamDialog(c, m) })
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Advance(time.Second)
	createBtn, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "team_create"))
	if !ok {
		t.Fatal("missing Create button")
	}
	tt.ClickAt(ui.Point{X: createBtn.Bounds.X + createBtn.Bounds.W/2, Y: createBtn.Bounds.Y + createBtn.Bounds.H/2})
	tt.Frame()
	if !m.teamEdit.open {
		t.Fatal("saving 2-member group without coordinator should remain open")
	}
	// Dropping to 1 member auto-assigns coordinator on save.
	removeSquadMember(&m.teamEdit.team, 1)
	tt.Frame()
	createBtn, _ = tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "team_create"))
	tt.ClickAt(ui.Point{X: createBtn.Bounds.X + createBtn.Bounds.W/2, Y: createBtn.Bounds.Y + createBtn.Bounds.H/2})
	tt.Frame()
	if m.teamEdit.open {
		t.Fatal("saving 1-member group should auto-assign coordinator and close")
	}
	if saved := m.Teams[len(m.Teams)-1]; saved.GroupLead != r1.ID {
		t.Fatalf("expected auto-assigned coordinator %q, got %q", r1.ID, saved.GroupLead)
	}
}

func TestGroupEditorRendersInlineMemberModelPickersWithoutExpandOrLabel(t *testing.T) {
	m := pageFor(settings.New().Model)
	if len(m.Roles) < 2 {
		t.Fatal("expected at least two preview roles")
	}
	r1, r2 := m.Roles[0], m.Roles[1]
	m.teamEdit = teamEditor{
		open: true,
		team: viewmodel.Team{
			DraftID:   "01020304-0506-4708-890a-0b0c0d0e0f11",
			Name:      "Inline Models",
			GroupLead: r1.ID,
			Members:   []string{r1.ID, r2.ID},
		},
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		m.dialogs(c)
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-CN")
	tt.Frame()
	tt.Advance(time.Second)

	inheritLabel := testCatalog.In("zh-CN", "team_group_member_inherit")
	modelLabel := testCatalog.In("zh-CN", "teams_model")
	pickerButtons := 0
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.Contains(info.Name, modelLabel) {
			pickerButtons++
		}
	}
	if pickerButtons != 2 || !tt.HasText(inheritLabel) {
		t.Fatalf("expected 2 inline member model pickers showing %q without expanding rows, got %d in %q", inheritLabel, pickerButtons, tt.Texts())
	}
	for _, text := range tt.Texts() {
		if text == modelLabel {
			t.Fatalf("did not expect standalone %q label inside member list: %q", modelLabel, tt.Texts())
		}
	}
	leadIdx := slices.Index(tt.Texts(), testCatalog.In("zh-CN", "team_group_lead"))
	membersIdx := slices.Index(tt.Texts(), testCatalog.In("zh-CN", "team_members"))
	if leadIdx < 0 || membersIdx < 0 || leadIdx >= membersIdx {
		t.Fatalf("expected group lead field (%d) above members (%d) in %q", leadIdx, membersIdx, tt.Texts())
	}
	if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
		t.Fatalf("reads=%v writes=%v store=%v static=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
	}
}

func TestRosterGridOpensFilteredRole(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Roles = []viewmodel.Role{
		{ID: "one", Name: "Writer", Key: "writer"},
		{ID: "two", Name: "Reviewer", Key: "reviewer", Description: "Inspect patches"},
	}
	m.query[tabBots] = ""
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		m.render(c, true)
	}, 1080, 810, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	search := testCatalog.In("en", "settings_search")
	field, ok := tt.AccessByRole(ui.RoleTextField, search)
	if !ok {
		t.Fatal("no roster filter")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + 10, Y: field.Bounds.Y + 10})
	tt.Type("PAT")
	tt.Frame()
	tt.Type("CHES")
	tt.Frame()
	if field, ok := tt.AccessByRole(ui.RoleTextField, search); !ok || !field.Focused || field.Value != "PATCHES" || m.query[tabBots] != "PATCHES" {
		t.Fatalf("filter lost focus or text: %+v", field)
	}
	if _, found := tt.AccessByRole(ui.RoleButton, "Writer"); found {
		t.Fatal("unmatched role is still visible")
	}
	if err := tt.Click("Reviewer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.roleEdit.open || m.roleEdit.role.ID != "two" {
		t.Fatal("the card did not open the filtered role")
	}
}
