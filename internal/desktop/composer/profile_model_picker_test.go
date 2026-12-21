package composer

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type profilePickerActions struct{ Actions }

func (profilePickerActions) Stop() {}

func profilePickerTester(s *State, ctx *Context, width, height int) *ui.Tester {
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(float32(width)), style.Height(float32(height)), style.Justify(style.End)).Children(func() {
			View(c, s, ctx, profilePickerActions{})
		})
	}, width, height, "en")
	tt.Frame()
	return tt
}

func TestProfileModelSearchRetainsInputAcrossNotifications(t *testing.T) {
	ctx := &Context{SingleModel: true, Docked: true}
	for _, name := range []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon", "Theta", "Alphabet"} {
		ctx.Models = append(ctx.Models, Model{ID: name, Name: name, Provider: "Provider"})
	}
	state := New("Beta")
	tt := profilePickerTester(state, ctx, 640, 580)
	defer tt.Close()
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Type("alph")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Alpha"); !ok {
		t.Fatal(tt.Texts())
	}
	for _, part := range []Part{NoticePart, ActivityPart, RunPart, ToolbarPart} {
		state.Refresh(part)
		tt.Frame()
		if input, ok := tt.AccessNamed(i18n.In("en", "search")); !ok || !input.Focused || input.Value != "alph" {
			t.Fatalf("search after part %d: %+v", part, input)
		}
	}
	tt.Type("abet")
	tt.Frame()
	if input, ok := tt.AccessNamed(i18n.In("en", "search")); !ok || !input.Focused || input.Value != "alphabet" {
		t.Fatalf("search did not keep the caret and full query: %+v", input)
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Alpha"); ok {
		t.Fatal("query was lost after refresh", tt.Texts())
	}
	row, ok := tt.AccessByRole(ui.RoleListItem, "Alphabet")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(row.Bounds.Center())
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleButton, "Alphabet"); !ok || state.Model != "Alphabet" || state.picker {
		t.Fatal(tt.Texts())
	}
}

func TestProfileModelPickerSingleSelectAndNoRolesTeams(t *testing.T) {
	uitest.Parallel(t)
	ctx := &Context{
		SingleModel: true,
		Docked:      true,
		Models: []Model{
			{ID: "openai/gpt-5", Name: "GPT-5", CanonicalID: "gpt-5", Provider: "OpenAI", Family: "openai", Reasoning: true, Efforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
			{ID: "proxy/gpt-5", Name: "GPT-5", CanonicalID: "gpt-5", Provider: "Proxy Hub", ProviderTag: "responses", Family: "openai", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "high"},
			{ID: "anthropic/claude-sonnet", Name: "Claude Sonnet", CanonicalID: "claude-sonnet", Provider: "Anthropic", Family: "anthropic", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "high"},
		},
		// Roles and Teams must never surface in the single-model workbench picker.
		Roles: []Role{{ID: "role-1", Name: "Reviewer Bot"}},
		Teams: []Team{{ID: "team-1", Name: "Engineering Squad", Members: []Member{{ID: "role-1", Name: "Reviewer Bot"}}}},
	}
	state := New("openai/gpt-5")
	state.Effort = 2
	state.Features = map[string]string{"speed": "fast"}

	tt := profilePickerTester(state, ctx, 640, 480)
	trigger, ok := tt.AccessByRole(ui.RoleButton, "GPT-5")
	if !ok || trigger.HasPopup != ui.PopupListBox || trigger.Expanded {
		t.Fatalf("unexpected trigger: %+v; texts=%q", trigger, tt.Texts())
	}
	if _, oldMenu := tt.AccessByRole(ui.RoleMenuButton, "GPT-5"); oldMenu {
		t.Fatal("profileModelMenu still renders legacy RoleMenuButton")
	}

	tt.ClickAt(trigger.Bounds.Center())
	tt.Frame()

	// Multi-channel GPT-5 is auto-expanded; brand strip shows brands without Bots/Groups.
	if _, ok := tt.AccessByRole(ui.RoleList, i18n.In("en", "composer_model_settings")); !ok {
		t.Fatalf("ModelPickerPanel listbox missing: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Proxy Hub"); !ok {
		t.Fatalf("selected multi-channel model did not auto-expand its channels: %q", tt.Texts())
	}
	for _, forbidden := range []string{
		i18n.In("en", "composer_rail_bots"),
		i18n.In("en", "composer_rail_groups"),
		"Reviewer Bot",
		"Engineering Squad",
	} {
		if _, found := tt.AccessNamed(forbidden); found || tt.HasText(forbidden) {
			t.Fatalf("single-model picker exposed forbidden role/team control %q: %q", forbidden, tt.Texts())
		}
	}
	if _, hasEffort := tt.AccessByRole(ui.RoleRadioGroup, i18n.In("en", "composer_effort")); hasEffort {
		t.Fatalf("single-model picker should not render effort strip: %q", tt.Texts())
	}

	// Clicking a reasoning model selects it immediately, resets effort/features, and closes.
	row, ok := tt.AccessByRole(ui.RoleListItem, "Claude Sonnet")
	if !ok {
		t.Fatalf("missing Claude Sonnet option: %q", tt.Texts())
	}
	tt.ClickAt(row.Bounds.Center())
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if state.Model != "anthropic/claude-sonnet" || state.Effort != 0 || state.Features != nil {
		t.Fatalf("selection state = model:%q effort:%v features:%v", state.Model, state.Effort, state.Features)
	}
	if state.picker {
		t.Fatal("picker state remained open after selecting a model")
	}
	if _, stillOpen := tt.AccessByRole(ui.RoleList, i18n.In("en", "composer_model_settings")); stillOpen {
		t.Fatal("picker popover stayed open after single-click selection")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Claude Sonnet"); !ok {
		t.Fatalf("trigger did not update to chosen model: %q", tt.Texts())
	}
}

func TestProfileModelPickerCancelAndNoticeOpenModelPicker(t *testing.T) {
	uitest.Parallel(t)
	ctx := &Context{
		SingleModel: true,
		Docked:      true,
		Models: []Model{
			{ID: "p/alpha", Name: "Alpha", Provider: "Provider A", Family: "openai"},
			{ID: "p/beta", Name: "Beta", Provider: "Provider B", Family: "anthropic"},
		},
	}
	state := New("p/alpha")
	state.Effort = 3
	state.Features = map[string]string{"speed": "fast"}
	// Simulate stale rail state from a prior non-single-model context.
	state.modelPickerState.Brand = kit.ModelRailRoles

	tt := profilePickerTester(state, ctx, 640, 480)

	// Programmatic OpenModelPicker (used by workbench Notice action) opens the panel.
	state.OpenModelPicker()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Beta"); !ok {
		t.Fatalf("OpenModelPicker did not open single-model picker with models: %q", tt.Texts())
	}

	// Escape cancels without mutating model, effort, or features.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if state.picker {
		t.Fatal("Escape did not close profile model picker")
	}
	if state.Model != "p/alpha" || state.Effort != 3 || state.Features["speed"] != "fast" {
		t.Fatalf("Escape mutated state: model=%q effort=%v features=%v", state.Model, state.Effort, state.Features)
	}

	// Reopen via trigger and cancel by clicking trigger again.
	trigger, ok := tt.AccessByRole(ui.RoleButton, "Alpha")
	if !ok {
		t.Fatalf("missing trigger: %q", tt.Texts())
	}
	tt.ClickAt(trigger.Bounds.Center())
	tt.Frame()
	if !state.picker {
		t.Fatal("trigger click did not open picker")
	}
	tt.ClickAt(trigger.Bounds.Center())
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if state.picker || state.Model != "p/alpha" {
		t.Fatalf("re-clicking trigger did not cancel cleanly: open=%v model=%q", state.picker, state.Model)
	}
}

func TestProfileModelPickerReadonlyEmptyAndNarrow(t *testing.T) {
	uitest.Parallel(t)

	t.Run("readonly blocks and closes", func(t *testing.T) {
		uitest.Parallel(t)
		ctx := &Context{
			SingleModel: true,
			Docked:      true,
			Models:      []Model{{ID: "p/a", Name: "Alpha", Provider: "P"}, {ID: "p/b", Name: "Beta", Provider: "P"}},
		}
		state := New("p/a")
		tt := profilePickerTester(state, ctx, 640, 480)
		state.OpenModelPicker()
		tt.Frame()
		if !state.picker {
			t.Fatal("picker did not open before readonly")
		}
		ctx.Readonly = true
		state.Refresh(ToolbarPart, DraftPart)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if state.picker {
			t.Fatal("switching to readonly did not close open picker")
		}
		trigger, ok := tt.AccessByRole(ui.RoleButton, "Alpha")
		if !ok || !trigger.Disabled {
			t.Fatalf("readonly trigger should be disabled: %+v", trigger)
		}
		state.OpenModelPicker()
		tt.Frame()
		if state.picker {
			t.Fatal("OpenModelPicker opened while readonly")
		}
	})

	t.Run("empty models keeps management action", func(t *testing.T) {
		uitest.Parallel(t)
		var managed bool
		ctx := &Context{
			SingleModel:   true,
			Docked:        true,
			ProfileModels: ProfileModelsEmpty,
			SelectModel:   func() { managed = true },
		}
		state := New("")
		state.OpenModelPicker()
		tt := profilePickerTester(state, ctx, 400, 360)
		if state.picker {
			t.Fatal("empty models should clear picker open flag")
		}
		btn, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_no_model"))
		if !ok || btn.Disabled {
			t.Fatalf("missing empty model management button: %+v; texts=%q", btn, tt.Texts())
		}
		tt.ClickAt(btn.Bounds.Center())
		tt.Frame()
		if !managed {
			t.Fatal("clicking empty model button did not invoke SelectModel")
		}
	})

	t.Run("narrow inline toolbar contains popover", func(t *testing.T) {
		uitest.Parallel(t)
		ctx := &Context{
			SingleModel: true,
			Docked:      true,
			ToolbarCompactSlot: func(c *ui.Context) {
				ui.ButtonBase().Label("Tools").Style(style.Width(64), style.Height(32))
			},
			Models: []Model{
				{ID: "p/1", Name: "Very Long Model Display Name", Provider: "Provider One", Family: "openai"},
				{ID: "p/2", Name: "Compact Choice", Provider: "Provider Two", Family: "anthropic"},
			},
		}
		state := New("p/1")
		tt := profilePickerTester(state, ctx, 360, 420)
		trigger, ok := tt.AccessByRole(ui.RoleButton, "Very Long Model Display Name")
		if !ok || trigger.Bounds.W != 32 || trigger.Bounds.H != 32 {
			t.Fatalf("compact inline trigger should collapse to 32x32 icon: %+v", trigger)
		}
		tt.ClickAt(trigger.Bounds.Center())
		tt.Frame()
		panel, ok := tt.AccessByRole(ui.RolePopup, "")
		if !ok {
			for _, e := range tt.AccessAll() {
				if e.Role == ui.RolePopup {
					panel, ok = e, true
					break
				}
			}
		}
		if !ok {
			t.Fatalf("narrow picker popover did not open: %q", tt.Texts())
		}
		if panel.Bounds.X < -0.5 || panel.Bounds.X+panel.Bounds.W > 360.5 {
			t.Fatalf("narrow popover overflows 360px window: %+v", panel.Bounds)
		}
		row, ok := tt.AccessByRole(ui.RoleListItem, "Compact Choice")
		if !ok {
			t.Fatalf("missing Compact Choice in narrow popover: %q", tt.Texts())
		}
		tt.ClickAt(row.Bounds.Center())
		tt.Frame()
		if state.Model != "p/2" || state.picker {
			t.Fatalf("narrow selection failed: model=%q open=%v", state.Model, state.picker)
		}
	})
}
