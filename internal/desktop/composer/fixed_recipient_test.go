package composer

import (
	"fmt"
	"testing"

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
			choice := state.MemberModels["reviewer"]
			tt := openModelControls(state, ctx, viewport.width, layerMain)
			for _, label := range []string{"Current team", "Other team", "Reviewer", "Partner", i18n.In("en", "composer_team_lead"), i18n.In("en", "composer_feature_fast")} {
				if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
					t.Fatalf("published an unrelated control: %s", label)
				}
			}
			if slider, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); ok {
				tt.ClickAt(slider.Bounds.X+slider.Bounds.W-25, slider.Bounds.Y+slider.Bounds.H/2)
				tt.Frame()
			} else {
				t.Fatal("available effort slider is missing")
			}
			if !choice.Overridden || choice.Effort != 1 || state.Effort != 0 {
				t.Fatalf("effort did not update only the fixed role: role %+v, lead effort %v", choice, state.Effort)
			}
			clickModelControl(t, tt, ui.RoleButton, "JSON output")
			if choice.InheritFeatures || choice.Features["format"] != "json" || state.Features["format"] != "" {
				t.Fatalf("feature did not update only the fixed role: role %+v, lead features %v", choice, state.Features)
			}
			clickModelControl(t, tt, ui.RoleButton, "Role model")
			if _, ok := tt.AccessByRole(ui.RoleButton, "Lead model"); ok {
				t.Fatal("the fixed role is offered a lead-only model")
			}
			if effort, ok := tt.AccessByRole(ui.RoleOption, "deep"); !ok || !effort.Selected {
				t.Fatalf("the picker did not carry the role's effort: %+v", effort)
			}
			clickModelControl(t, tt, ui.RoleButton, "Plain role model")
			if state.Model != "lead" || state.Team != "current" || state.member != "partner" || state.MemberModels["partner"].Model != "role" ||
				!choice.Overridden || choice.Model != "plain" || choice.Effort != 0 || len(choice.Features) != 0 {
				t.Fatalf("model selection escaped the fixed role or retained unsupported options: role %+v, lead %q, team %q, active member %q", choice, state.Model, state.Team, state.member)
			}
			if _, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); ok || tt.HasText(i18n.In("en", "composer_effort_unavailable")) {
				t.Fatal("a model without effort still shows effort controls")
			}
			for _, label := range []string{"Empty feature", i18n.In("en", "composer_feature_fast"), i18n.In("en", "composer_effort_reset")} {
				if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
					t.Fatalf("a model without options still shows %q", label)
				}
			}
			clickModelControl(t, tt, ui.RoleButton, "Plain role model")
			if tt.HasText(i18n.In("en", "composer_effort_unavailable")) {
				t.Fatal("the model picker shows an effort column for an unsupported model")
			}
			delete(state.MemberModels, "reviewer")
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
			var savedTeam, savedRole, savedModel string
			ctx.SaveTeamMemberModel = func(teamID, roleID string, ch *MemberModel) {
				savedTeam, savedRole, savedModel = teamID, roleID, ch.Model
			}
			for i := 0; i < 8; i++ {
				ctx.Teams[0].Members = append(ctx.Teams[0].Members, Member{ID: fmt.Sprint(i), Name: fmt.Sprintf("Member %d", i)})
			}
			tt := openModelControls(state, ctx, viewport.width, layerMain)
			for _, label := range []string{"Current team", "Other team", "Outsider", i18n.In("en", "composer_execution_model"), i18n.In("en", "composer_switch_execution"), i18n.In("en", "composer_team_lead")} {
				if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
					t.Fatalf("the fixed team offered %q", label)
				}
			}
			if state.member != "reviewer" {
				t.Fatalf("the foreign member was not replaced by the first group member: %q", state.member)
			}
			clickModelControl(t, tt, ui.RoleButton, "Member 7")
			if state.member != "7" {
				t.Fatal("the fixed team's last member was unreachable")
			}
			clickModelControl(t, tt, ui.RoleButton, "Reviewer")
			clickModelControl(t, tt, ui.RoleButton, "Role model")
			clickModelControl(t, tt, ui.RoleButton, "Plain role model")
			if choice := state.MemberModels["reviewer"]; choice.Model != "plain" || !choice.Overridden || state.Model != "lead" {
				t.Fatalf("editing a member also edited the lead: choice %+v, lead %q", choice, state.Model)
			}
			if savedTeam != "current" || savedRole != "reviewer" || savedModel != "plain" {
				t.Fatalf("expected persistent team member save, got team=%q role=%q model=%q", savedTeam, savedRole, savedModel)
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
	clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_switch_execution"))
	clickModelControl(t, tt, ui.RoleButton, "Other team")
	if selected != "other" || state.Team != "other" {
		t.Fatalf("team switching no longer uses SelectTeam: %q, %q", selected, state.Team)
	}
	// Switching back to a standalone model clears the team selection.
	clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_switch_execution"))
	clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "all"))
	clickModelControl(t, tt, ui.RoleButton, "Other lead model")
	if selected != "" || state.Team != "" || state.Model != "other-lead" {
		t.Fatalf("switching back to standalone model failed: selected=%q team=%q model=%q", selected, state.Team, state.Model)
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
		Teams: []Team{
			{ID: "current", Name: "Current team", Members: []Member{{ID: "reviewer", Name: "Reviewer"}, {ID: "partner", Name: "Partner"}}},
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
		compact := width < compactWidth
		root := ui.Column(c).Fill().Justify(ui.End).Padding(12)
		if compact {
			root.AlignItems(ui.Start).Children(func() { state.settingsButton(c, ctx, nil) })
		} else {
			root.AlignItems(ui.End).Children(func() { state.modelChip(c, ctx, nil) })
		}
	}, width, 680, "en")
}

func clickModelControl(t *testing.T, tt *ui.Tester, role ui.Role, label string) {
	t.Helper()
	button, ok := tt.AccessByRole(role, label)
	if !ok {
		t.Fatalf("missing control %q: %q", label, tt.Texts())
	}
	tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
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
	choice := state.MemberModels["reviewer"]
	tt := openModelControls(state, ctx, 760, layerMain)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_model_inherit")); ok {
		t.Fatal("inherit reset button appeared when role was not overridden")
	}
	clickModelControl(t, tt, ui.RoleButton, "Role model")
	clickModelControl(t, tt, ui.RoleButton, "Plain role model")
	if !choice.Overridden {
		t.Fatal("picking a model did not mark role overridden")
	}
	clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_model_inherit"))
	if choice.Overridden {
		t.Fatal("inherit reset button did not clear role override")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_model_inherit")); ok {
		t.Fatal("inherit reset button remained visible after clearing override")
	}
}
