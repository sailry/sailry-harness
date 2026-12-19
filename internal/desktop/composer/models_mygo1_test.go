//go:build mygo1

package composer

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestModelsMountedEffortReset(t *testing.T) {
	uitest.Parallel(t)
	state := New("model")
	state.Effort = 0
	ctx := &Context{Models: []Model{{ID: "model", Name: "Example", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "low"}}}
	state.OpenModelPicker()
	mounts := 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Align(style.End), style.Justify(style.End), style.Padding(12)).Children(func() {
			ui.Dynamic(func() {
				state.observe(ToolbarPart)
				mounts++
				state.modelChip(c, ctx, nil)
			})
		})
	}, 640, 480, "en")
	reset := i18n.In("en", "composer_effort_reset")
	button, ok := tt.AccessByRole(ui.RoleButton, reset)
	if !ok || !button.Disabled || !tt.HasText("low") {
		t.Fatalf("initial controls: %+v %q", button, tt.Texts())
	}
	slider, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort"))
	if !ok {
		t.Fatal("missing effort slider")
	}
	tt.ClickAt(ui.Point{X: slider.Bounds.X + slider.Bounds.W - 32, Y: slider.Bounds.Y + slider.Bounds.H/2})
	tt.Frame()
	button, ok = tt.AccessByRole(ui.RoleButton, reset)
	if !ok || button.Disabled || !tt.HasText("high") || state.Effort != 1 {
		t.Fatalf("slider did not update the mounted controls: effort=%v button=%+v texts=%q", state.Effort, button, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tt.Frame()
	if state.Effort != 0 || tt.HasText("high") || !state.picker || mounts != 1 {
		t.Fatalf("reset: effort=%v open=%t mounts=%d button=%+v texts=%q", state.Effort, state.picker, mounts, button, tt.Texts())
	}
}

func TestModelsMountedPersistentResetAfterRefresh(t *testing.T) {
	uitest.Parallel(t)
	state := New("model")
	state.Effort = 1
	state.Features["speed"] = "fast"
	ctx := &Context{LongTaskMode: new(true), Models: []Model{{
		ID: "model", Name: "Example", Reasoning: true, LongTaskDriver: "Codex",
		Efforts: []string{"low", "high"}, DefaultEffort: "low",
		Features: []Feature{{ID: "speed", Options: []FeatureOption{{ID: "fast"}}}},
	}}}
	state.OpenModelPicker()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Align(style.End), style.Justify(style.End), style.Padding(12)).Children(func() {
			ui.Dynamic(func() {
				state.observe(ToolbarPart)
				state.modelChip(c, ctx, nil)
			})
		})
	}, 640, 480, "en")
	state.Refresh(ToolbarPart)
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_effort_reset"))
	if !ok || button.Disabled || !tt.HasText(persistentLabel) {
		t.Fatalf("initial controls: %+v %q", button, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tt.Frame()
	if state.Effort != 1 || len(state.Features) != 0 || !state.picker || !tt.HasText(persistentLabel) {
		t.Fatalf("persistent reset: effort=%v features=%v open=%t button=%+v texts=%q", state.Effort, state.Features, state.picker, button, tt.Texts())
	}
}

func TestModelsMountedSelectionSurvivesPageChanges(t *testing.T) {
	uitest.Parallel(t)
	state := New("a")
	ctx := &Context{Models: []Model{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta", Reasoning: true, Efforts: []string{"low", "high"}}}}
	var window kit.ModelSelectionWindow
	var ticket *kit.ModelSelection
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		window.BeginFrame(c, "workspace", "draft", nil)
		ui.Column().Style(style.Size(style.Fill), style.Align(style.End), style.Justify(style.End), style.Padding(12)).Children(func() {
			ui.Dynamic(func() {
				state.observe(ToolbarPart)
				state.modelChip(c, ctx, nil)
				if state.picker {
					ticket = state.trackModelSelection(c, ctx, ui.Rect{})
				}
			})
		})
	}, 640, 480, "en")
	click := func(role ui.AccessRole, name string) {
		t.Helper()
		row, ok := tt.AccessByRole(role, name)
		if !ok {
			t.Fatalf("missing %q: %q", name, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		tt.Frame()
	}
	label := i18n.In("en", "composer_model_settings") + ": "
	click(ui.RoleButton, label+"Alpha")
	first := ticket
	if first == nil || !first.Active() {
		t.Fatal("missing selection ticket")
	}
	click(ui.RoleButton, "Alpha")
	click(ui.RoleListItem, "Beta")
	click(ui.RoleRadio, "low")
	if !first.Active() || ticket != first || state.layer != layerMain || state.Model != "b" || state.Effort != 0 {
		t.Fatalf("page changes lost the selection: active=%t model=%q effort=%g page=%d", first.Active(), state.Model, state.Effort, state.layer)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, label+"Beta"); !ok || state.picker || first.Active() || first.Context().Err() == nil {
		t.Fatalf("dismiss did not retire the selection and update the trigger: %q", tt.Texts())
	}
}
