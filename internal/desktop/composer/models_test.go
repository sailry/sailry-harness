package composer

import (
	"fmt"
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

func TestModelSelectionKeepsListMounted(t *testing.T) {
	uitest.Parallel(t)
	state := New("Model 00")
	ctx := &Context{}
	for i := range 60 {
		name := fmt.Sprintf("Model %02d", i)
		ctx.Models = append(ctx.Models, Model{ID: name, Name: name, Provider: "Example", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "low"})
	}
	state.OpenModelList()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Padding(12)).Children(func() {
			state.toolbar(c, ctx, nil, func() bool { return false })
		})
	}, 880, 720, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	check := func(step string, fn func()) {
		t.Helper()
		before := len(tt.Remakes())
		fn()
		tt.Frame()
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && rec.Made >= len(ctx.Models) {
				t.Errorf("%s: %s remade %d nodes", step, rec.At, rec.Made)
			}
		}
	}
	for _, name := range []string{"Model 01", "Model 02", "Model 03", "Model 00"} {
		row, ok := tt.AccessByRole(ui.RoleListItem, name)
		if !ok {
			t.Fatalf("missing %s in model list: %q", name, tt.Texts())
		}
		at := row.Bounds.Center()
		tt.Press(at, 0)
		check("while pressed", func() { state.Refresh(ToolbarPart, RunPart) })
		check(name, func() { tt.Release(at) })
		selected, ok := tt.AccessByRole(ui.RoleListItem, name)
		if !ok || !selected.Selected || !state.picker || state.Model != name || state.layer != layerModels {
			t.Fatalf("wrong selection %q: %+v, model=%q, layer=%d", name, selected, state.Model, state.layer)
		}
		check("background", func() { state.Refresh(ToolbarPart, RunPart) })
	}
	ctx.Models[1].Name = "Model 01 (renamed)"
	state.Refresh(ToolbarPart)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Model 01 (renamed)"); !ok {
		t.Error("open menu missed a changed catalog entry")
	}
	ctx.Models[1].Locked = true
	state.Refresh(ToolbarPart)
	tt.Frame()
	if err := tt.Click("Model 01 (renamed)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if state.Model != "Model 00" {
		t.Fatal("accepted a newly locked model")
	}
	if err := tt.Click("Model 02"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if state.Model != "Model 02" {
		t.Fatal("did not accept an unlocked model")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.picker || !tt.HasText("Model 02") {
		t.Fatal("closing the panel did not refresh the chip")
	}

}

func TestCustomPickerTracksSelectionWhileOpen(t *testing.T) {
	uitest.Parallel(t)
	state := New("a")
	var props kit.ModelSelectProps
	var mounts int
	ctx := &Context{
		Models: []Model{{ID: "a", Name: "One"}, {ID: "b", Name: "Two", Reasoning: true, Efforts: []string{"low", "high"}, DefaultEffort: "low"}},
		ModelPicker: func(_ *ui.Context, p kit.ModelSelectProps) {
			mounts++
			props = p
			ui.Text(p.Model)
		},
	}
	state.OpenModelList()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		state.mountModelChip(c, ctx, nil)
	}, 880, 720, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if props.Model != "a" || props.OnChange == nil {
		t.Fatal("missing initial custom picker")
	}
	first := mounts
	state.Refresh(ToolbarPart, RunPart)
	tt.Frame()
	if mounts != first {
		t.Fatal("unrelated refresh rebuilt custom picker")
	}
	props.OnChange("b", "high")
	tt.Frame()
	if props.Model != "b" || props.Effort != "high" {
		t.Fatalf("stale selection %s %s", props.Model, props.Effort)
	}
	props.OnChange("b", "low")
	tt.Frame()
	if props.Effort != "low" {
		t.Fatal("second choice ignored")
	}
}

func TestCustomModelButtonSurvivesBackgroundRefresh(t *testing.T) {
	uitest.Parallel(t)
	state := New("a")
	ctx := &Context{Models: []Model{{ID: "a", Name: "First"}, {ID: "b", Name: "Next"}}}
	var mounts, clicks int
	ctx.ModelControlHint = &TrayNotice{ModelHint: true, Text: "Action", OnAction: func() { t.Error("stale action") }}
	ctx.ModelControl = func(c *ui.Context, name, draft string, compact bool, open *bool, width float32, hint *TrayNotice, controls func(*ui.Context)) {
		mounts++
		ui.Button(name + draft).OnClick(hint.OnAction)
		ui.Text(hint.Text)
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		state.toolbar(c, ctx, nil, func() bool { return false })
	}, 820, 520, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	button, ok := tt.Find("First")
	if !ok {
		t.Fatalf("missing control: %v", tt.Texts())
	}
	before := mounts
	tt.Press(button.Center(), 0)
	ctx.ModelControlHint = &TrayNotice{ModelHint: true, Text: "Action", OnAction: func() { clicks++ }}
	for range 5 {
		state.Refresh()
		tt.Frame()
	}
	tt.Release(button.Center())
	tt.Frame()
	if mounts != before || clicks != 1 {
		t.Errorf("background rebuilt the trigger %d times, clicks=%d", mounts-before, clicks)
	}
	ctx.ModelControlHint.Text = "Changed"
	state.Refresh(NoticePart)
	tt.Frame()
	if !tt.HasText("Changed") {
		t.Fatal("missed notice edit")
	}
	state.Draft = "!"
	state.Refresh(DraftPart)
	tt.Frame()
	if !tt.HasText("First!") {
		t.Fatal("missed draft edit")
	}
	state.Model = "b"
	state.Refresh(ToolbarPart)
	tt.Frame()
	if !tt.HasText("Next!") {
		t.Fatal("missed model change")
	}
}
