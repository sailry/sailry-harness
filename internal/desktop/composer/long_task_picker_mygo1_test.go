//go:build mygo1

package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestLongTaskEffortControls(t *testing.T) {
	for _, driver := range []string{"Codex", "OpenAI Responses", ""} {
		t.Run(driver, func(t *testing.T) {
			uitest.Parallel(t)
			s, ctx := fixedModelFixture()
			s.Team, s.Effort = "", 1
			ctx.LongTaskMode = new(true)
			m := &ctx.Models[0]
			m.LongTaskDriver, m.Reasoning, m.Efforts, m.DefaultEffort = driver, true, []string{"low", "high"}, "low"
			m.Features = []Feature{{ID: "speed", Options: []FeatureOption{{ID: "fast"}}}}
			s.Features["speed"] = "fast"
			ctx.Commands = []Reference{{ID: "reasoning", Kind: Page}, {ID: "model", Kind: Page}}
			s.ref.at.marker = '/'
			tt := openModelControls(s, ctx, 760, layerMain)
			native := driver != ""
			_, slider := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort"))
			if tt.HasText("Persistent") != native || tt.HasText("high") == native || slider == native {
				t.Fatalf("wrong effort presentation for %q: %v", driver, tt.Texts())
			}
			rows := s.rows(nil, ctx)
			if (len(rows) == 1 && rows[0].ID == "model") != native {
				t.Fatalf("wrong slash commands: %+v", rows)
			}
			if native {
				s.choose(nil, ctx, nil, Reference{Kind: EffortCommand, Insert: "low"})
				if s.Effort != 1 {
					t.Fatal("a stale command changed the fixed effort")
				}
				clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_effort_reset"))
				if s.Effort != 1 || len(s.Features) != 0 {
					t.Fatal("reset must clear features without changing the fixed effort")
				}
				clickModelControl(t, tt, ui.RoleButton, "Lead model")
				if tt.HasText("low") || tt.HasText("high") {
					t.Fatalf("picker exposed fixed efforts: %v", tt.Texts())
				}
				clickModelControl(t, tt, ui.RoleListItem, "Lead model")
			}
			if msg := s.message(ctx); !msg.LongTask || msg.Effort != "high" {
				t.Fatalf("long task lost the fixed effort: %+v", msg)
			}
			*ctx.LongTaskMode, s.Running, ctx.ActiveLongTask = false, true, true
			s.Refresh(RunPart)
			tt.Frame()
			if tt.HasText("Persistent") != native || tt.HasText("high") == native || s.message(ctx).LongTask {
				t.Fatalf("running task changed the next draft or lost its mode: %v", tt.Texts())
			}
			s.Running, ctx.ActiveLongTask = false, false
			s.Refresh(RunPart)
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "composer_effort")); !ok || tt.HasText("Persistent") || !tt.HasText("high") {
				t.Fatalf("did not restore effort: %v", tt.Texts())
			}
		})
	}
}

func TestLongTaskMountedPicker(t *testing.T) {
	uitest.Parallel(t)
	s, ctx := fixedModelFixture()
	s.Team, s.Effort = "", 1
	ctx.LongTaskMode = new(bool)
	m := &ctx.Models[0]
	m.LongTaskDriver, m.Reasoning, m.Efforts = "Codex", true, []string{"low", "high"}
	ctx.Models[1].Reasoning = true
	var data kit.ModelSelectProps
	ctx.ModelPicker = func(_ *ui.Context, p kit.ModelSelectProps) { data = p }
	s.drawModelPicker(nil, ctx)
	stale := data.OnChange
	*ctx.LongTaskMode = true
	stale(m.ID, "low")
	s.drawModelPicker(nil, ctx)
	if data.Effort != "Persistent" || len(data.Models[0].Efforts) != 0 || len(data.Models[1].Efforts) == 0 {
		t.Fatalf("unexpected effort options: %+v", data)
	}
	data.OnChange(m.ID, "low")
	data.OnChange(m.ID, "Persistent")
	if s.Effort != 1 {
		t.Fatalf("changed original effort: %v", s.Effort)
	}
	*ctx.LongTaskMode = false
	s.drawModelPicker(nil, ctx)
	if data.Effort != "high" || len(data.Models[0].Efforts) != 2 {
		t.Fatalf("missing fixed efforts: %+v", data)
	}
}

func TestLongTaskGeometryAcrossAdmission(t *testing.T) {
	uitest.Parallel(t)
	tt, s, ctx, _ := discussionComposer(t, false, 760)
	ctx.LongTaskMode = new(true)
	s.Mode = Code
	s.Refresh(ToolbarPart)
	label := i18n.In("en", "composer_long_task")
	tt.Frame()
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	text, visible := tt.Find(label)
	if !ok || !visible || button.Bounds.H != 32 {
		t.Fatalf("selected task missing: %+v", button)
	}
	for _, stage := range []string{"admitting", "running", "stopped", "completed"} {
		ctx.ActiveLongTask = stage == "admitting" || stage == "running"
		s.Running = stage == "running"
		s.Thinking = s.Running
		s.Refresh(RunPart)
		tt.Frame()
		role := ui.RoleButton
		if ctx.ActiveLongTask {
			role = ui.RoleStatus
		}
		el, ok := tt.AccessByRole(role, label)
		rect, visible := tt.Find(label)
		if !ok || !visible || el.Bounds != button.Bounds || rect != text {
			t.Fatalf("%s: chip %v -> %v, text %v -> %v", stage, button.Bounds, el.Bounds, text, rect)
		}
	}
}

func TestLongTaskHintShowsOneBlocker(t *testing.T) {
	uitest.Parallel(t)
	s, ctx := fixedModelFixture()
	ctx.LongTaskMode = new(false)
	s.Mode, s.Running, ctx.Models[0].NoTools = Plan, true, true
	var got string
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Effect(func() { s.observe(ToolbarPart); got = s.longTaskHint(c, ctx) })
	}, 390, 100)
	check := func(key string) {
		t.Helper()
		s.Refresh(ToolbarPart)
		tt.Frame()
		if s.canRunLongTask(ctx, s.Chosen(ctx.Models)) && !s.Running || got != i18n.In("en", key) {
			t.Fatalf("expected disabled hint %s, got %q", key, got)
		}
	}
	check("composer_long_task_busy")
	s.Running = false
	check("composer_long_task_execution")
	s.Mode = Code
	check("composer_long_task_tools")
	ctx.Models = nil
	check("composer_select_model")
}
