package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMountedModelPickerUsesComposerSelection(t *testing.T) {
	uitest.Parallel(t)
	s := New("a")
	s.Effort = 0
	s.Features["format"] = "json"
	var data kit.ModelSelectProps
	locked := 0
	var hints []string
	ctx := &Context{
		PreconnectModel: func(id string) { hints = append(hints, id) },
		Models: []Model{
			{ID: "a", Name: "Same", Provider: "A", Reasoning: true, Efforts: []string{"low", "high"}, Features: []Feature{
				{ID: "speed", Options: []FeatureOption{{ID: "fast"}, {ID: "ultrafast"}}},
			}},
			{ID: "b", Name: "Same", Provider: "B", Badge: "Example", ManagedSource: "provider", Reasoning: true, Efforts: []string{"minimal", "medium"}},
			{ID: "locked", Locked: true},
			{ID: "hidden"},
		},
		ModelPicker: func(_ *ui.Context, p kit.ModelSelectProps) { data = p },
		ModelPickerHooks: &kit.ModelPickerHooks{
			OnLockedClick: func(_ *ui.Context, o kit.ModelOption) {
				if o.ID == "locked" {
					locked++
				}
			},
			TransformModels: func(opts []kit.ModelOption) []kit.ModelOption { return opts[:3] },
		},
	}
	if !s.drawModelPicker(nil, ctx) || data.Model != "a" || data.Effort != "low" || len(data.Models) != 3 ||
		len(data.Models[0].SpeedOptions) != 2 || data.Models[1].ManagedSource != "provider" || data.Models[1].Badge != "Example" {
		t.Fatalf("missing mounted model data: %+v", data)
	}
	data.Models[0].Efforts[0] = "other"
	data.Models[2].Locked = false
	data.OnChange("hidden", "")
	data.OnChange("missing", "")
	data.OnChange("locked", "")
	data.OnChange("b", "missing")
	data.OnSpeedChange("missing")
	if locked != 1 || s.Model != "a" || s.Features["speed"] != "" || ctx.Models[0].Efforts[0] != "low" {
		t.Fatal("selection bypassed the offered models, supported options or lock")
	}
	data.OnChange("a", "high")
	data.OnSpeedChange("fast")
	if msg := s.message(ctx); msg.Effort != "high" || msg.Features["speed"] != "fast" || msg.Features["format"] != "json" {
		t.Fatal("effort or feature change was not preserved in the message")
	}
	data.OnSpeedChange("")
	if _, ok := s.Features["speed"]; ok {
		t.Fatal("disabled speed feature retained")
	}
	data.OnChange("b", "")
	data.OnSpeedChange("ultrafast")
	if len(hints) != 1 || hints[0] != "b" {
		t.Fatalf("expected only the selected model to preconnect: %v", hints)
	}
	if msg := s.message(ctx); msg.Model != "b" || msg.Effort != "medium" || len(msg.Features) != 0 {
		t.Fatalf("wrong model, default effort or leaked feature: %+v", msg)
	}
}

func TestMountedModelPickerHonorsRecipientAndReadOnly(t *testing.T) {
	uitest.Parallel(t)
	s := New("a")
	ctx := &Context{Models: []Model{{ID: "a"}, {ID: "b"}}}
	var choose func(string, string)
	ctx.ModelPicker = func(_ *ui.Context, p kit.ModelSelectProps) { choose = p.OnChange }
	if !s.drawModelPicker(nil, ctx) {
		t.Fatal("direct model selection unavailable")
	}
	for _, set := range []func(*Context){
		func(c *Context) { c.Child = true },
		func(c *Context) { c.Readonly = true },
		func(c *Context) { c.SingleModel = true },
		func(c *Context) { c.HideModelPicker = true },
		func(c *Context) { c.FixedRecipient.Role = "fixed" },
	} {
		scoped := *ctx
		set(&scoped)
		if s.drawModelPicker(nil, &scoped) {
			t.Fatal("restricted scope exposed a direct model picker")
		}
	}
	s.Role = "bot"
	choose("b", "")
	if s.Model != "a" || s.Role != "bot" || s.drawModelPicker(nil, ctx) {
		t.Fatal("model selection replaced a recipient")
	}
}

func TestMountedPickerHonorsFilteredFeatures(t *testing.T) {
	uitest.Parallel(t)
	s := New("a")
	s.Effort = 0
	ctx := &Context{
		Models: []Model{{ID: "a", Reasoning: true, Efforts: []string{"low", "high"}, Features: []Feature{
			{ID: "speed", Options: []FeatureOption{{ID: "fast"}, {ID: "ultrafast"}}},
		}}},
		ModelPickerHooks: &kit.ModelPickerHooks{TransformModels: func(options []kit.ModelOption) []kit.ModelOption {
			options[0].Efforts = options[0].Efforts[:1]
			options[0].SpeedOptions = options[0].SpeedOptions[:1]
			return options
		}},
		ModelPicker: func(_ *ui.Context, p kit.ModelSelectProps) {
			p.Models[0].Efforts[0] = "high"
			p.Models[0].SpeedOptions[0].ID = "ultrafast"
			p.OnChange("a", "high")
			p.OnSpeedChange("ultrafast")
		},
	}
	if !s.drawModelPicker(nil, ctx) || s.Effort != 0 || s.Features["speed"] != "" {
		t.Fatal("filtered effort or speed was selectable")
	}
}

func TestComposerSelectionSurvivesToolbarRefresh(t *testing.T) {
	var window kit.ModelSelectionWindow
	var data kit.ModelSelectProps
	state := New("a")
	ctx := &Context{
		Models:      []Model{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"}},
		ModelPicker: func(_ *ui.Context, props kit.ModelSelectProps) { data = props },
	}
	tt := uitest.Fast(func(c *ui.Context) {
		window.BeginFrame(c, "conversation", "draft", nil)
		View(c, state, ctx, profilePickerActions{})
	}, 880, 560, "en")
	defer tt.Close()
	tt.Frame()
	state.OpenModelPicker()
	tt.Frame()
	first := data.SelectionContext
	if first == nil || first.Err() != nil {
		t.Fatal("missing selection context")
	}
	for range 4 {
		state.Refresh()
		tt.Frame()
		if first.Err() != nil || data.SelectionContext != first || !state.ModelPickerOpen() {
			t.Fatal("toolbar refresh cancelled the active selection")
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.ModelPickerOpen() || first.Err() == nil {
		t.Fatal("dismissal retained the selection")
	}
}

func TestMountedModelPickerRejectsPreviousDraft(t *testing.T) {
	var window kit.ModelSelectionWindow
	var data kit.ModelSelectProps
	state := New("a")
	state.OpenModelPicker()
	ctx := &Context{
		Models:      []Model{{ID: "a"}, {ID: "b"}},
		ModelPicker: func(_ *ui.Context, props kit.ModelSelectProps) { data = props },
	}
	draft := ui.NewSignal("first")
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Dynamic(func() {
			window.BeginFrame(c, "workspace", draft.Get(), nil)
			state.observe(ToolbarPart)
			defer window.FinishFrame()
			if state.ModelPickerOpen() {
				state.drawModelPicker(c, ctx)
			}
		})
	}, 400, 200)
	tt.Frame()
	if data.SelectionContext == nil {
		t.Fatal("composer did not share the window picker")
	}
	previous := data
	draft.Set("next")
	tt.Frame()
	if state.ModelPickerOpen() || previous.SelectionContext.Err() == nil {
		t.Fatal("old draft retained a live picker")
	}
	state.OpenModelPicker()
	tt.Frame()
	previous.OnChange("b", "")
	if state.Model != "a" {
		t.Fatal("late result changed the current model")
	}
	data.OnChange("b", "")
	if state.Model != "b" {
		t.Fatal("current picker could not change the model")
	}
	window.Cancel()
	if data.SelectionContext.Err() == nil {
		t.Fatal("closing the window retained the active request")
	}
}
