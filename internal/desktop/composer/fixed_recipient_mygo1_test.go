//go:build mygo1

package composer

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestFixedModelRecipientPopovers(t *testing.T) {
	for _, viewport := range []struct {
		name  string
		width int
	}{{"wide", 760}, {"compact", 300}} {
		t.Run(viewport.name+"/role", func(t *testing.T) {
			uitest.Parallel(t)
			state, ctx := fixedModelFixture()
			ctx.FixedRecipient = FixedRecipient{Role: "reviewer"}
			state.member = "partner"
			var savedRoleID string
			var savedChoice *MemberModel
			ctx.SaveRoleModel = func(id string, ch *MemberModel) {
				savedRoleID = id
				if ch != nil {
					cp := *ch
					savedChoice = &cp
				}
			}
			tt := openModelControls(state, ctx, viewport.width, layerMain)
			for _, label := range []string{"Current team", "Other team", "Partner", "Reviewer", i18n.In("en", "composer_switch_execution"), "Lead model"} {
				if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
					t.Fatalf("published an unrelated control: %s", label)
				}
			}
			if _, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); !ok {
				t.Fatal("fixed role model controls should render an effort slider")
			}
			if !tt.HasText("Role model") || !tt.HasText("light") {
				t.Fatalf("fixed role controls missing model/effort: %q", tt.Texts())
			}
			state.TeamLocked = true
			state.Refresh(ToolbarPart)
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); !ok {
				t.Fatal("TeamLocked during background config save should not hide or disable effort slider")
			}
			state.TeamLocked = false
			state.Refresh(ToolbarPart)
			tt.Frame()
			// Opening the model picker from the fixed role controls and picking another model syncs via SaveRoleModel.
			clickModelControl(t, tt, ui.RoleButton, "Role model")
			clickModelControl(t, tt, ui.RoleListItem, "Plain role model")
			if savedRoleID != "reviewer" || savedChoice == nil || savedChoice.Model != "plain" || !savedChoice.Overridden {
				t.Fatalf("SaveRoleModel = (%q, %+v), want (reviewer, model=plain overridden=true)", savedRoleID, savedChoice)
			}
			state.picker, state.settings = true, true
			delete(state.MemberModels, "reviewer")
			state.Refresh(ToolbarPart)
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleButton, "Lead model"); ok || !tt.HasText(i18n.In("en", "composer_model_empty")) {
				t.Fatal("a missing fixed role fell back to editing the lead")
			}
		})
		t.Run(viewport.name+"/team", func(t *testing.T) {
			uitest.Parallel(t)
			state, ctx := fixedModelFixture()
			ctx.FixedRecipient = FixedRecipient{Team: "current"}
			state.member = "outsider"
			state.SelectTeam = func(id string) bool { t.Fatalf("fixed composer tried to select team %q", id); return false }
			editedTeam := ""
			ctx.EditTeam = func(id string) { editedTeam = id }
			for i := 0; i < 8; i++ {
				ctx.Teams[0].Members = append(ctx.Teams[0].Members, Member{ID: fmt.Sprint(i), Name: fmt.Sprintf("Member %d", i)})
			}
			tt := openModelControls(state, ctx, viewport.width, layerMain)
			for _, label := range []string{"Current team", "Other team", "Outsider", i18n.In("en", "composer_execution_model"), i18n.In("en", "composer_switch_execution")} {
				if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
					t.Fatalf("the fixed team offered %q", label)
				}
			}
			if _, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); ok {
				t.Fatal("fixed team info card should not render an effort slider")
			}
			if !tt.HasText("Current team") {
				t.Fatalf("fixed team card missing group name: %q", tt.Texts())
			}
			if state.member != "reviewer" {
				t.Fatalf("the foreign member was not replaced by the first group member: %q", state.member)
			}
			clickModelControl(t, tt, ui.RoleButton, "Member 7")
			if state.member != "7" {
				t.Fatal("the fixed team's last member was unreachable")
			}
			clickModelControl(t, tt, ui.RoleButton, "Reviewer")
			if state.member != "reviewer" || !tt.HasText("Role model") || !tt.HasText("deep") {
				t.Fatalf("focused member preview missing Reviewer model summary: member=%q texts=%q", state.member, tt.Texts())
			}
			count := 0
			for _, text := range tt.Texts() {
				if text == "Reviewer" {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("team member pill should not repeat bot name (expected only avatar label once, got %d): %q", count, tt.Texts())
			}
			clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_edit_group"))
			if editedTeam != "current" {
				t.Fatalf("edit group clicked = %q, want current", editedTeam)
			}
		})
	}
}

func TestUnscopedModelPopoverKeepsTeamSwitching(t *testing.T) {
	uitest.Parallel(t)
	state, ctx := fixedModelFixture()
	ctx.Families = []Family{{ID: "", Label: "all"}}
	selected := ""
	state.SelectTeam = func(id string) bool { selected = id; return true }
	tt := openModelControls(state, ctx, 760, layerMain)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_switch_execution")); ok {
		t.Fatal("switch footer button should be removed from team card")
	}
	clickModelControl(t, tt, ui.RoleButton, "Current team")
	clickModelControl(t, tt, ui.RoleListItem, "Groups")
	clickModelControl(t, tt, ui.RoleListItem, "Other team")
	if selected != "other" || state.Team != "other" {
		t.Fatalf("team switching no longer uses SelectTeam: %q, %q", selected, state.Team)
	}
	// Switching back to a standalone model clears the team selection.
	clickModelControl(t, tt, ui.RoleButton, "Other team")
	clickModelControl(t, tt, ui.RoleListItem, "Other lead model")
	if selected != "" || state.Team != "" || state.Model != "other-lead" {
		t.Fatalf("switching back to standalone model failed: selected=%q team=%q model=%q", selected, state.Team, state.Model)
	}
}

func TestUnscopedBotPopoverSwitchesViaTitle(t *testing.T) {
	uitest.Parallel(t)
	state, ctx := fixedModelFixture()
	ctx.Families = []Family{{ID: "", Label: "all"}}
	state.Team, state.Role = "", "reviewer"
	selectedRole := "reviewer"
	state.SelectRole = func(id string) bool { selectedRole = id; return true }
	tt := openModelControls(state, ctx, 760, layerMain)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_switch_execution")); ok {
		t.Fatal("switch footer button should be removed from bot card")
	}
	if _, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); ok {
		t.Fatal("bot card should not render an effort slider")
	}
	if !tt.HasText("Reviews code") || !tt.HasText("Role model") || !tt.HasText("deep") {
		t.Fatalf("bot card missing bio or model summary: %q", tt.Texts())
	}
	clickModelControl(t, tt, ui.RoleButton, "Reviewer")
	clickModelControl(t, tt, ui.RoleListItem, i18n.In("en", "provider_all"))
	clickModelControl(t, tt, ui.RoleListItem, "Other lead model")
	if selectedRole != "" || state.Role != "" || state.Model != "other-lead" {
		t.Fatalf("switching from bot to standalone model failed: selectedRole=%q role=%q model=%q", selectedRole, state.Role, state.Model)
	}
}

func fixedModelFixture() (*State, *Context) {
	state := New("lead")
	state.Team, state.Effort = "current", 0
	state.MemberModels = map[string]*MemberModel{
		"reviewer": {Model: "role", InheritFeatures: true},
		"partner":  {Model: "role"},
		"outsider": {Model: "role"},
	}
	return state, &Context{
		HideExecutionLocation: true,
		Models: []Model{
			{ID: "lead", Name: "Lead model", Provider: "Fixture"},
			{ID: "other-lead", Name: "Other lead model", Provider: "Fixture"},
		},
		MemberModels: []Model{
			{ID: "role", Name: "Role model", Provider: "Fixture", Reasoning: true, Efforts: []string{"light", "deep"},
				Features: []Feature{{ID: "format", Options: []FeatureOption{{ID: "json", Name: "JSON output"}}}}},
			{ID: "plain", Name: "Plain role model", Provider: "Fixture", Features: []Feature{{ID: "empty", Name: "Empty feature"}}},
		},
		Roles: []Role{
			{ID: "reviewer", Name: "Reviewer", Description: "Reviews code", ModelSummary: "Role model · deep"},
			{ID: "partner", Name: "Partner", Description: "Pairs on tasks", ModelSummary: "Role model · light"},
			{ID: "outsider", Name: "Outsider", ModelSummary: "Role model"},
		},
		Teams: []Team{
			{ID: "current", Name: "Current team", LeadID: "reviewer", Members: []Member{{ID: "reviewer", Name: "Reviewer", ModelSummary: "Role model · deep"}, {ID: "partner", Name: "Partner", ModelSummary: "Role model · light"}}},
			{ID: "other", Name: "Other team", Members: []Member{{ID: "outsider", Name: "Outsider"}}},
		},
	}
}

func openModelControls(state *State, ctx *Context, width int, page layer) *ui.Tester {
	state.width = float32(width)
	state.OpenModels(ctx)
	state.layer = page
	return uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End), s.Padding(12))
		root.Style(s.Align(s.End)).Children(func() {
			ui.Dynamic(func() { state.observe(ToolbarPart); state.observe(RunPart); state.modelChip(c, ctx, nil) })
		})
	}, width, 680, "en")
}

func clickModelControl(t *testing.T, tt *ui.Tester, role ui.AccessRole, label string) {
	t.Helper()
	button, ok := tt.AccessByRole(role, label)
	if !ok {
		t.Fatalf("missing control %q: %q", label, tt.Texts())
	}
	tt.ClickAt(button.Bounds.Center())
	tt.Frame()
}

func TestEmptyExecutorCatalogKeepsModelControls(t *testing.T) {
	uitest.Parallel(t)
	state, ctx := fixedModelFixture()
	state.Team = ""
	ctx.Teams = nil
	tt := openModelControls(state, ctx, 760, layerMain)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_execution_model")); ok || state.layer != layerMain {
		t.Fatal("the empty catalog opened an executor choice")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Lead model"); !ok {
		t.Fatalf("missing model picker: %q", tt.Texts())
	}
}

func TestFixedRoleModelResetToInherit(t *testing.T) {
	uitest.Parallel(t)
	state, ctx := fixedModelFixture()
	ctx.FixedRecipient = FixedRecipient{Role: "reviewer"}
	tt := openModelControls(state, ctx, 760, layerMain)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_model_inherit")); ok {
		t.Fatal("inherit reset button should not appear")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Role model"); !ok {
		t.Fatalf("fixed role controls should expose clickable inline model picker: %q", tt.Texts())
	}
	if !tt.HasText("Role model") || !tt.HasText("light") {
		t.Fatalf("fixed role controls missing model/effort: %q", tt.Texts())
	}
}

func TestBotCardOmitsFastToggle(t *testing.T) {
	uitest.Parallel(t)
	state, ctx := fixedModelFixture()
	speedFeature := Feature{
		ID: "speed", Name: "Speed",
		Options: []FeatureOption{{ID: "fast", Name: "Fast"}, {ID: "ultrafast", Name: "Ultrafast"}},
	}
	ctx.MemberModels[0].Features = []Feature{speedFeature}
	// Unscoped Project chat with a Bot selected still renders the read-only botCard without a Fast toggle.
	state.Team, state.Role = "", "reviewer"
	tt := openModelControls(state, ctx, 760, layerMain)
	for _, label := range []string{
		i18n.In("en", "composer_feature_fast"),
		i18n.In("en", "composer_feature_off") + " · " + i18n.In("en", "composer_feature_fast"),
		i18n.In("en", "composer_feature_fast") + " · " + i18n.In("en", "composer_feature_description"),
	} {
		if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
			t.Fatalf("bot card unexpectedly rendered fast toggle button %q", label)
		}
	}
}
