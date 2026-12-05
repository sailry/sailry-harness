package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A model's row opens its efforts without choosing it; the effort's row
// chooses. A model without efforts is chosen from its row.
func TestModelPickerChoosesAtAClickedEffort(t *testing.T) {
	uitest.Parallel(t)
	ctx := &Context{Models: []Model{
		{ID: "a", Name: "Alpha", Provider: "P", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "low"},
		{ID: "b", Name: "Beta", Provider: "P", Reasoning: true, Efforts: []string{"low", "medium", "high"}, DefaultEffort: "low"},
		{ID: "c", Name: "Gamma", Provider: "P"},
	}}
	state := New("a")
	state.layer = layerModels
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column(c).Size(640, 400).Children(func() {
			if state.layer == layerModels {
				state.modelPicker(c, ctx, ctx.Models, nil, nil)
			}
		})
	}, 640, 400, "en")
	click := func(name string) {
		t.Helper()
		row, ok := tester.Access(name)
		if !ok {
			t.Fatalf("no %q row: %q", name, tester.Texts())
		}
		tester.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
		tester.Frame()
	}

	if tester.HasText("medium") {
		t.Fatal("the bottom effort bar shows another model's efforts before a click")
	}
	click("Beta")
	if state.Model != "b" || state.layer != layerModels {
		t.Fatalf("clicking a reasoning model should select it and keep picker open for effort: model %q, layer %v", state.Model, state.layer)
	}
	if !tester.HasText("medium") {
		t.Fatalf("the clicked model's efforts are missing: %q", tester.Texts())
	}
	click("medium")
	if state.Model != "b" || state.Effort != 1 || state.layer != layerMain {
		t.Fatalf("the effort chose model %q at %v, layer %v", state.Model, state.Effort, state.layer)
	}

	state.layer = layerModels
	tester.Frame()
	click("Gamma")
	if state.Model != "c" || state.layer != layerMain {
		t.Fatalf("a model without efforts was not chosen from its row: %q", state.Model)
	}
}

func TestOpenModelPickerAndDottedCanonicalExpansion(t *testing.T) {
	uitest.Parallel(t)

	// OpenModelPicker jumps directly into layerModels when no model is selected.
	empty := New("")
	empty.OpenModelPicker()
	if !empty.picker || empty.layer != layerModels {
		t.Fatalf("OpenModelPicker with empty model: picker=%v layer=%v, want true/layerModels", empty.picker, empty.layer)
	}

	// OpenModelPicker stays on layerMain when a model is already chosen.
	chosen := New("prov/gpt-5.2")
	chosen.OpenModelPicker()
	if !chosen.picker || chosen.layer != layerMain {
		t.Fatalf("OpenModelPicker with chosen model: picker=%v layer=%v, want true/layerMain", chosen.picker, chosen.layer)
	}

	// Dotted multi-channel model IDs normalize via kit.CanonicalModelKey so they auto-expand.
	chosen.openUnifiedPicker(Model{ID: "prov-a/gpt-5.2", Name: "GPT-5.2", CanonicalID: "gpt-5.2"}, "")
	if !chosen.modelPickerState.Expanded["gpt-5-2"] {
		t.Fatalf("expected canonical dotted key gpt-5-2 expanded, got %+v", chosen.modelPickerState.Expanded)
	}
}

func TestTeamChipOmitsModelInfo(t *testing.T) {
	uitest.Parallel(t)
	ctx := &Context{
		Models: []Model{
			{ID: "standalone", Name: "Standalone Model", Provider: "OpenAI"},
			{ID: "lead-model", Name: "Lead Model", Provider: "Anthropic", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "high"},
		},
		Teams: []Team{{
			ID:     "squad",
			Name:   "Squad",
			LeadID: "lead-bot",
			Members: []Member{
				{ID: "lead-bot", Name: "Lead Bot"},
			},
		}},
	}
	// When a team is active, the composer chip shows only the team name without model text or "No models".
	state := New("standalone")
	state.Team = "squad"
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Row(c).Size(640, 80).Children(func() {
			state.modelChip(c, ctx, nil)
		})
	}, 640, 80, "en")
	if !tt.HasText("Squad") {
		t.Fatalf("team chip should render team name: %q", tt.Texts())
	}
	for _, forbidden := range []string{"No models", "Standalone Model", "Lead Model"} {
		if tt.HasText(forbidden) {
			t.Fatalf("team chip should not render %q: %q", forbidden, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Model and effort: Squad"); !ok {
		t.Fatalf("team chip label should contain only team name: %q", tt.Texts())
	}

	// Configuring a lead MemberModel still keeps the composer chip showing only the team name.
	state.MemberModels = map[string]*MemberModel{
		"lead-bot": {Model: "lead-model", Effort: 1},
	}
	tt.Frame()
	for _, forbidden := range []string{"No models", "Standalone Model", "Lead Model"} {
		if tt.HasText(forbidden) {
			t.Fatalf("team chip with lead MemberModel should not render %q: %q", forbidden, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Model and effort: Squad"); !ok {
		t.Fatalf("team chip label with lead MemberModel should contain only team name: %q", tt.Texts())
	}
}
