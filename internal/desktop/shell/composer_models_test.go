package shell

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// composerPicker opens the model picker of a composer in a window width
// wide, from the model chip or, at the compact width, from the settings
// popover: Claude Opus 5.5 at medium. The frame it leaves is the first of
// the picker's page: no time has passed since the press. calm tells
// that the composer asked for no frame at rest before that, so one asked
// for with the picker open is the picker's.
func composerPicker(t *testing.T, width int, scale float32, prepare func(*composer.State, *composer.Context)) (tt *ui.Tester, comp *composer.State, calm bool) {
	t.Helper()
	tt, comp, _ = composerWith(t, width, prepare)
	comp.Team, comp.Model, comp.Effort, comp.Features = "", "claude-opus-5-5", 2, nil
	comp.Refresh()
	tt.SetScale(scale)
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)
	calm = !tt.FrameRequested()
	openControls(t, tt, zh("composer_model_settings")+": ", zh("composer_settings"))
	pressButton(t, tt, "Claude Opus 5.5") // the controls' model, which opens the picker
	return tt, comp, calm
}

// modelPickerAt is composerPicker once the popover is at rest, drawn at
// twice the size for probe.
func modelPickerAt(t *testing.T, width int, prepare func(*composer.State, *composer.Context)) (tt *ui.Tester, comp *composer.State, calm bool) {
	t.Helper()
	tt, comp, calm = composerPicker(t, width, 2, prepare)
	rest(tt)
	return tt, comp, calm
}

// demoPicker is modelPickerAt over the demo's models, one provider with
// capability marks and scores: DeepSeek V4.1 Pro at medium. prepare changes
// the models of each frame.
func demoPicker(t *testing.T, prepare func(models []composer.Model)) *ui.Tester {
	t.Helper()
	tt, comp, _ := composerWith(t, 960, func(_ *composer.State, ctx *composer.Context) {
		ctx.Models, ctx.Families, ctx.Teams = preview.DemoModels(), preview.DemoFamilies, nil
		if prepare != nil {
			prepare(ctx.Models)
		}
	})
	comp.Team, comp.Model, comp.Effort, comp.Features = "", "deepseek-v4.1-pro", 2, nil
	comp.Refresh()
	tt.SetScale(2)
	tt.Frame()
	tt.Frame()
	openControls(t, tt, zh("composer_model_settings")+": ", zh("composer_settings"))
	pressButton(t, tt, preview.DemoModel) // the controls' model, which opens the picker
	rest(tt)
	return tt
}

// groupHeader is the picker's group named by its provider: the disclosure
// that folds its models.
func groupHeader(t *testing.T, tt *ui.Tester, provider string) ui.AccessInfo {
	t.Helper()
	header, ok := tt.AccessByRole(ui.RoleDisclosure, provider)
	if !ok {
		t.Fatalf("no group named %q: %q", provider, tt.Texts())
	}
	return header
}

// brandTile is a tile in the top horizontal brand filter bar.
func brandTile(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	bar, ok := tt.AccessByRole(ui.RoleList, zh("provider_type"))
	if !ok {
		t.Fatalf("no brand bar %q: %q", zh("provider_type"), tt.Texts())
	}
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleListItem && e.Name == name && inside(e.Bounds, bar.Bounds) {
			return e
		}
	}
	t.Fatalf("no brand tile %q in %v: %q", name, bar.Bounds, tt.Texts())
	return ui.AccessInfo{}
}

// effortRow is the effort segmented strip's radio button of a level.
func effortRow(t *testing.T, tt *ui.Tester, level string) ui.AccessInfo {
	t.Helper()
	row, ok := tt.AccessByRole(ui.RoleRadio, level)
	if !ok {
		t.Fatalf("no effort row %q: %q", level, tt.Texts())
	}
	return row
}

// clickRest clicks an element at its middle and lets the panel rest.
func clickRest(tt *ui.Tester, e ui.AccessInfo) {
	tt.ClickAt(ui.Point{X: e.Bounds.X + e.Bounds.W/2, Y: e.Bounds.Y + e.Bounds.H/2})
	rest(tt)
}

// near is whether two lengths are one, within half a DIP.
func near(a, b float32) bool { return a-b <= 0.5 && b-a <= 0.5 }

// openControls opens the model controls' popover from the model chip, whose
// name starts with chip, or without one from the compact settings button,
// and lets its entrance end.
func openControls(t *testing.T, tt *ui.Tester, chip, settings string) {
	t.Helper()
	for _, prefix := range []string{chip, settings} {
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleButton && strings.HasPrefix(e.Name, prefix) {
				tt.ClickAt(ui.Point{X: e.Bounds.X + e.Bounds.W/2, Y: e.Bounds.Y + e.Bounds.H/2})
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				return
			}
		}
	}
	t.Fatalf("no control %q or %q: %q", chip, settings, tt.Texts())
}

// pickerContained fails unless one popover shows, in the window, and holds
// the effort segmented bar named heading and the rows of the models named.
// It returns the popover's box.
func pickerContained(t *testing.T, tt *ui.Tester, when, heading string, window ui.Rect, models ...string) ui.Rect {
	t.Helper()
	panels, menus := popups(tt)
	if len(panels) != 1 || menus != 0 {
		t.Fatalf("%s: %d popovers and %d menu elements, want the one panel", when, len(panels), menus)
	}
	panel := panels[0].Bounds
	if !inside(panel, window) {
		t.Errorf("%s: the panel %v leaves the window %v", when, panel, window)
	}
	effGroup, ok := tt.AccessByRole(ui.RoleRadioGroup, heading)
	if !ok {
		t.Fatalf("%s: no effort strip named %q: %q", when, heading, tt.Texts())
	}
	if effGroup.Bounds.W <= 0 || effGroup.Bounds.H <= 0 || effGroup.Bounds.Y < panel.Y-0.5 || effGroup.Bounds.Y+effGroup.Bounds.H > panel.Y+panel.H+0.5 {
		t.Errorf("%s: the effort strip %v is outside the panel %v", when, effGroup.Bounds, panel)
	}
	efforts := effortRows(tt)
	if len(efforts) == 0 {
		t.Errorf("%s: no effort options: %q", when, tt.Texts())
	}
	for _, name := range models {
		model := modelRow(t, tt, name)
		if !inside(model.Bounds, panel) {
			t.Errorf("%s: the model row %q is %v, past the panel %v", when, name, model.Bounds, panel)
		}
	}
	return panel
}

// atRest fails when the picker asks for frames with nothing moving.
func atRest(t *testing.T, tt *ui.Tester, calm bool, when string) {
	t.Helper()
	tt.Advance(time.Second)
	switch {
	case !tt.FrameRequested():
	case calm:
		t.Errorf("the picker asks for frames %s", when)
	default:
		t.Errorf("the composer asked for frames at rest before its picker opened, and does %s", when)
	}
}

// rest lets the panel's motion end.
func rest(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
}

// modelRow is the picker's row of the model named name.
func modelRow(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	row, ok := tt.AccessByRole(ui.RoleListItem, name)
	if !ok {
		t.Fatalf("no model row %q: %q", name, tt.Texts())
	}
	return row
}

// point moves the pointer onto a row without clicking it.
func point(tt *ui.Tester, row ui.AccessInfo) {
	tt.MoveTo(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + row.Bounds.H/2})
	tt.Frame()
}

// effortRows are the effort segmented strip's options, in order.
func effortRows(tt *ui.Tester) []ui.AccessInfo {
	var rows []ui.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleRadio {
			rows = append(rows, e)
		}
	}
	return rows
}

// effortNames are the efforts the strip lists and the one it checks.
func effortNames(tt *ui.Tester) (names []string, checked string) {
	for _, e := range effortRows(tt) {
		names = append(names, e.Name)
		if e.Checked || e.Selected {
			checked = e.Name
		}
	}
	return names, checked
}

// pressEffort clicks the effort strip's option of a level.
func pressEffort(t *testing.T, tt *ui.Tester, level string) {
	t.Helper()
	row, ok := tt.AccessByRole(ui.RoleRadio, level)
	if !ok {
		t.Fatalf("no effort option %q: %q", level, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
	rest(tt)
}

// popups are the popovers and menus that show.
func popups(tt *ui.Tester) (panels []ui.AccessInfo, menus int) {
	for _, e := range tt.AccessAll() {
		switch e.Role {
		case ui.RolePopup:
			panels = append(panels, e)
		case ui.RoleMenu, ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			menus++
		}
	}
	return panels, menus
}

// focusOf is the element with the keyboard focus.
func focusOf(tt *ui.Tester) (ui.AccessRole, string) {
	for _, e := range tt.AccessAll() {
		if e.Focused {
			return e.Role, e.Name
		}
	}
	return ui.RoleNone, ""
}

// inside is whether a box lies in another, within a rounding.
func inside(in, out ui.Rect) bool {
	return in.X >= out.X-0.5 && in.Y >= out.Y-0.5 && in.X+in.W <= out.X+out.W+0.5 && in.Y+in.H <= out.Y+out.H+0.5
}

// composerModels exercises the unified single-column ModelPickerPanel,
// including search input, top horizontal brand filter bar, expandable
// multi-channel model rows, and bottom segmented reasoning effort bar.
func composerModels(t *testing.T) {
	heading := zh("composer_effort")
	anthropic := []string{"Claude Opus 5.5", "Claude Sonnet 5.5", "Claude Haiku 5.5"}

	// The popover has the picker's size in the page's first frame, with no
	// time passed: every row is in it, where a press reaches it.
	for _, width := range []int{960, 440} {
		for _, scale := range []float32{1, 2} {
			t.Run(fmt.Sprintf("panel at once %d at %v", width, scale), func(t *testing.T) {
				tt, comp, _ := composerPicker(t, width, scale, nil)
				window := ui.Rect{W: float32(width), H: 520}
				pickerContained(t, tt, "as the picker opens", heading, window, anthropic...)
				pressButton(t, tt, "Claude Sonnet 5.5")
				pickerContained(t, tt, "after clicking a model", heading, window, anthropic...)
				pressEffort(t, tt, "low")
				if comp.Model != "claude-sonnet-5-5" || composer.Efforts[int(comp.Effort)] != "low" {
					t.Fatalf("the effort's row chose %q at effort %v, want claude-sonnet-5-5 at low", comp.Model, comp.Effort)
				}
				if panels, _ := popups(tt); len(panels) != 1 {
					t.Fatalf("%d popovers after choosing an effort, want the panel open", len(panels))
				}
				if _, ok := tt.AccessByRole(ui.RoleSlider, heading); !ok {
					t.Errorf("the panel is not back on its controls: %q", tt.Texts())
				}
				pressButton(t, tt, "Claude Sonnet 5.5")
				rest(tt)
				pickerContained(t, tt, "at rest", heading, window, anthropic...)
			})
		}
	}

	for _, mode := range []string{"dark", "light"} {
		t.Run("effort column "+mode, func(t *testing.T) {
			tt, _, calm := modelPickerAt(t, 960, nil)
			tt.SetDark(mode == "dark")
			rest(tt)
			panel := pickerContained(t, tt, "at rest", heading, ui.Rect{W: 960, H: 520}, anthropic...)
			strip, ok := tt.AccessByRole(ui.RoleRadioGroup, heading)
			if !ok {
				t.Fatalf("no effort strip %q: %q", heading, tt.Texts())
			}
			names, checked := effortNames(tt)
			if !slices.Equal(names, composer.Efforts) || checked != "medium" {
				t.Errorf("the effort strip lists %q with %q checked, want %q with medium", names, checked, composer.Efforts)
			}
			model := modelRow(t, tt, "Claude Opus 5.5")
			if !model.Selected {
				t.Errorf("the chosen model's row is not selected: %+v", model)
			}
			if model.Bounds.W < 300 || !inside(model.Bounds, panel) {
				t.Errorf("the model's row is %v, panel %v: want full single-column width inside panel", model.Bounds, panel)
			}
			if model.Bounds.Y+model.Bounds.H > strip.Bounds.Y+0.5 {
				t.Errorf("the effort strip %v overlaps or sits above the model row %v", strip.Bounds, model.Bounds)
			}
			// Effort radio segments sit horizontally in the bottom bar inside the panel.
			rows := effortRows(tt)
			for i, row := range rows {
				if !inside(row.Bounds, panel) || !inside(row.Bounds, strip.Bounds) {
					t.Errorf("the effort option %q is %v: strip %v, panel %v", row.Name, row.Bounds, strip.Bounds, panel)
				}
				if i > 0 && (!near(row.Bounds.Y, rows[0].Bounds.Y) || !near(row.Bounds.H, rows[0].Bounds.H) || row.Bounds.X < rows[i-1].Bounds.X+rows[i-1].Bounds.W-0.5) {
					t.Errorf("effort option %q %v is not horizontally aligned after %q %v", row.Name, row.Bounds, rows[i-1].Name, rows[i-1].Bounds)
				}
			}
			// Nothing moves once the panel is at rest.
			atRest(t, tt, calm, "at rest")
		})
	}

	// The efforts sit in the panel's bottom segmented bar, not a menu over it:
	// resting on a model with efforts opens nothing.
	t.Run("no effort popup", func(t *testing.T) {
		tt, _, calm := modelPickerAt(t, 960, nil)
		point(tt, modelRow(t, tt, "Claude Sonnet 5.5"))
		tt.Advance(time.Second)
		tt.Frame()
		if panels, menus := popups(tt); len(panels) != 1 || menus != 0 {
			t.Errorf("%d popovers and %d menu elements over a model with efforts, want the one panel", len(panels), menus)
		}
		if names, _ := effortNames(tt); !slices.Equal(names, composer.Efforts) {
			t.Errorf("the effort strip lists %q", names)
		}
		atRest(t, tt, calm, "with the pointer at rest on a model")
	})

	// Clicking another reasoning model selects it at its carried/default effort
	// while keeping the picker open so its bottom effort bar can be adjusted.
	t.Run("click another model", func(t *testing.T) {
		tt, comp, _ := modelPickerAt(t, 960, nil)
		clickRest(tt, brandTile(t, tt, zh("provider_gemini")))
		// Filtering away the chosen model hides the effort bar until a shown model is active.
		if names, _ := effortNames(tt); len(names) != 0 {
			t.Errorf("after filtering away the chosen model the effort strip lists %q, want empty", names)
		}
		clickRest(tt, modelRow(t, tt, "Gemini 3 Pro"))
		if names, checked := effortNames(tt); !slices.Equal(names, []string{"low", "high"}) || checked != "high" {
			t.Fatalf("on Gemini 3 Pro the effort strip lists %q with %q checked, want [low high] with high selected", names, checked)
		}
		if comp.Model != "gemini-3-pro" || comp.Effort != 1 {
			t.Fatalf("clicking Gemini 3 Pro selected %q at effort %v, want gemini-3-pro at high", comp.Model, comp.Effort)
		}
		pressEffort(t, tt, "low")
		if comp.Model != "gemini-3-pro" || comp.Effort != 0 {
			t.Fatalf("the effort strip chose %q at effort %v, want gemini-3-pro at low", comp.Model, comp.Effort)
		}
		if _, ok := tt.AccessByRole(ui.RoleSlider, heading); !ok {
			t.Fatalf("choosing an effort did not return to controls: %q", tt.Texts())
		}
		// Reopening and switching to a model that supports "low" carries that effort.
		pressButton(t, tt, "Gemini 3 Pro")
		rest(tt)
		clickRest(tt, brandTile(t, tt, zh("provider_anthropic")))
		clickRest(tt, modelRow(t, tt, "Claude Opus 5.5"))
		if _, checked := effortNames(tt); checked != "low" {
			t.Errorf("on Claude Opus 5.5 the effort strip checks %q, want low carried", checked)
		}
	})

	// Hovering over other rows leaves the bottom effort bar on the active/focused
	// model; keyboard focus updates it.
	t.Run("hover keeps the current column", func(t *testing.T) {
		short := []string{"low", "high"}
		tt, _, _ := modelPickerAt(t, 960, func(_ *composer.State, ctx *composer.Context) {
			ctx.Models = slices.Clone(ctx.Models)
			for i := range ctx.Models {
				if ctx.Models[i].ID == "claude-sonnet-5-5" {
					ctx.Models[i].Efforts = short
				}
			}
		})
		strip := func(when string, want []string) {
			t.Helper()
			if names, _ := effortNames(tt); !slices.Equal(names, want) {
				t.Fatalf("%s the effort strip lists %q, want %q", when, names, want)
			}
		}
		key := func(k ui.Key) {
			tt.Key(0, k)
			tt.Frame()
		}
		strip("as the picker opens", composer.Efforts)
		clickRest(tt, brandTile(t, tt, zh("provider_anthropic")))
		strip("filtered to Anthropic", composer.Efforts)
		// Focus the search field and step down through Anthropic models:
		// Claude Haiku 5.5 (no efforts) -> Claude Opus 5.5 (Efforts) -> Claude Sonnet 5.5 (short).
		search, ok := tt.AccessByRole(ui.RoleTextField, zh("search"))
		if !ok {
			t.Fatalf("no search box: %q", tt.Texts())
		}
		clickRest(tt, search)
		key(ui.KeyDown) // Claude Haiku 5.5
		strip("with focus on Claude Haiku 5.5", nil)
		point(tt, modelRow(t, tt, "Claude Sonnet 5.5"))
		strip("while hovering Claude Sonnet 5.5", nil)
		key(ui.KeyDown) // Claude Opus 5.5
		strip("with focus on Claude Opus 5.5", composer.Efforts)
		key(ui.KeyDown) // Claude Sonnet 5.5
		strip("with focus on Claude Sonnet 5.5", short)
		point(tt, modelRow(t, tt, "Claude Haiku 5.5"))
		strip("while hovering Claude Haiku 5.5", short)
		clickRest(tt, modelRow(t, tt, "Claude Sonnet 5.5"))
		strip("after clicking Claude Sonnet 5.5", short)
		point(tt, modelRow(t, tt, "Claude Haiku 5.5"))
		strip("after moving off the clicked model", short)
	})

	// Focusing a model without efforts hides the bottom effort bar while keeping
	// the panel width; clicking it chooses immediately and returns to controls.
	t.Run("model without efforts", func(t *testing.T) {
		tt, comp, _ := modelPickerAt(t, 960, nil)
		before, _ := popups(tt)
		clickRest(tt, brandTile(t, tt, zh("provider_anthropic")))
		search, ok := tt.AccessByRole(ui.RoleTextField, zh("search"))
		if !ok {
			t.Fatalf("no search box: %q", tt.Texts())
		}
		clickRest(tt, search)
		tt.Key(0, ui.KeyDown) // Claude Haiku 5.5
		rest(tt)
		after, _ := popups(tt)
		if len(before) != 1 || len(after) != 1 || after[0].Bounds.W != before[0].Bounds.W {
			t.Fatalf("the panel width changed from %+v to %+v over a model without efforts", before, after)
		}
		if _, ok := tt.AccessByRole(ui.RoleRadioGroup, heading); ok {
			t.Errorf("the effort strip still shows for a model without efforts")
		}
		if names, _ := effortNames(tt); len(names) != 0 {
			t.Errorf("a model without efforts lists %q", names)
		}
		clickRest(tt, modelRow(t, tt, "Claude Haiku 5.5"))
		if comp.Model != "claude-haiku-5-5" || comp.Effort != 0 {
			t.Errorf("clicking a model without efforts chose %q at effort %v", comp.Model, comp.Effort)
		}
		if _, ok := tt.AccessByRole(ui.RoleTextField, zh("search")); ok {
			t.Errorf("clicking a model without efforts did not return to controls: %q", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Claude Haiku 5.5"); !ok {
			t.Errorf("controls do not show the chosen model without efforts: %q", tt.Texts())
		}
	})

	// An effort's segment chooses the active model at that effort and returns
	// the popover to its controls.
	t.Run("choosing an effort", func(t *testing.T) {
		tt, comp, _ := modelPickerAt(t, 960, nil)
		pressButton(t, tt, "Claude Sonnet 5.5")
		pressEffort(t, tt, "high")
		if comp.Model != "claude-sonnet-5-5" || composer.Efforts[int(comp.Effort)] != "high" {
			t.Fatalf("the effort's row chose %q at effort %v, want claude-sonnet-5-5 at high", comp.Model, comp.Effort)
		}
		if panels, _ := popups(tt); len(panels) != 1 {
			t.Fatalf("%d popovers after choosing an effort, want the panel open", len(panels))
		}
		if _, ok := tt.AccessByRole(ui.RoleSlider, heading); !ok {
			t.Errorf("the panel is not back on its controls: %q", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleRadioGroup, heading); ok {
			t.Error("the effort strip shows on the controls")
		}
		// Reopening preserves the chosen effort and allows changing it.
		pressButton(t, tt, "Claude Sonnet 5.5")
		rest(tt)
		if _, checked := effortNames(tt); checked != "high" {
			t.Errorf("the chosen model's effort strip checks %q, want high", checked)
		}
		pressEffort(t, tt, "low")
		if comp.Model != "claude-sonnet-5-5" || composer.Efforts[int(comp.Effort)] != "low" {
			t.Errorf("the effort's row chose %q at effort %v, want claude-sonnet-5-5 at low", comp.Model, comp.Effort)
		}
	})

	// Search opens focused; Down moves into the model list, Up/Down move
	// through rows updating the effort bar, Enter selects, and Escape closes.
	t.Run("keys", func(t *testing.T) {
		tt, comp, _ := modelPickerAt(t, 960, nil)
		key := func(mods ui.Modifiers, k ui.Key, role ui.AccessRole, name string) {
			t.Helper()
			tt.Key(mods, k)
			tt.Frame()
			if r, n := focusOf(tt); r != role || n != name {
				t.Fatalf("after key %v with modifiers %v the focus is on %q (role %v), want %q (role %v)", k, mods, n, r, name, role)
			}
		}
		if role, name := focusOf(tt); role != ui.RoleTextField || name != zh("search") {
			t.Fatalf("the picker opens with focus on %q (role %v), want search box %q", name, role, zh("search"))
		}
		// Down from search enters the model list at the first option.
		key(0, ui.KeyDown, ui.RoleListItem, "GPT-5.2")
		key(0, ui.KeyDown, ui.RoleListItem, "Claude Haiku 5.5")
		if names, _ := effortNames(tt); len(names) != 0 {
			t.Errorf("with focus on a model without efforts the effort strip lists %q", names)
		}
		key(0, ui.KeyDown, ui.RoleListItem, "Claude Opus 5.5")
		if names, checked := effortNames(tt); !slices.Equal(names, composer.Efforts) || checked != "medium" {
			t.Errorf("with focus on Claude Opus 5.5 the effort strip lists %q with %q checked", names, checked)
		}
		key(0, ui.KeyDown, ui.RoleListItem, "Claude Sonnet 5.5")
		if names, checked := effortNames(tt); !slices.Equal(names, composer.Efforts) || checked != "medium" {
			t.Errorf("with focus on Claude Sonnet 5.5 the effort strip lists %q with %q checked", names, checked)
		}
		key(0, ui.KeyUp, ui.RoleListItem, "Claude Opus 5.5")
		key(0, ui.KeyDown, ui.RoleListItem, "Claude Sonnet 5.5")
		// Enter selects Claude Sonnet 5.5 while keeping the picker open for effort selection.
		tt.Key(0, ui.KeyEnter)
		rest(tt)
		if comp.Model != "claude-sonnet-5-5" {
			t.Fatalf("Enter chose %q, want claude-sonnet-5-5", comp.Model)
		}
		pressEffort(t, tt, "high")
		if comp.Model != "claude-sonnet-5-5" || composer.Efforts[int(comp.Effort)] != "high" {
			t.Fatalf("effort selection chose %q at effort %v, want claude-sonnet-5-5 at high", comp.Model, comp.Effort)
		}
		if _, ok := tt.AccessByRole(ui.RoleSlider, heading); !ok {
			t.Errorf("the panel is not back on its controls after choosing effort: %q", tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		rest(tt)
		if panels, _ := popups(tt); len(panels) != 0 {
			t.Errorf("Escape left %d popovers open", len(panels))
		}
	})

	// A narrow window keeps the single-column picker, model rows, and bottom
	// effort bar contained inside the window.
	t.Run("narrow window", func(t *testing.T) {
		tt, _, _ := modelPickerAt(t, 440, nil)
		panel := pickerContained(t, tt, "at rest", heading, ui.Rect{W: 440, H: 520}, anthropic...)
		strip, ok := tt.AccessByRole(ui.RoleRadioGroup, heading)
		if !ok || strip.Bounds.W <= 0 || strip.Bounds.Y < panel.Y-0.5 || strip.Bounds.Y+strip.Bounds.H > panel.Y+panel.H+0.5 {
			t.Errorf("the effort strip is %v (shown %v), the panel %v", strip.Bounds, ok, panel)
		}
		model := modelRow(t, tt, "Claude Opus 5.5")
		if model.Bounds.W < 80 || !inside(model.Bounds, panel) || model.Bounds.Y+model.Bounds.H > strip.Bounds.Y+0.5 {
			t.Errorf("the model's row is %v, the effort strip %v, the panel %v", model.Bounds, strip.Bounds, panel)
		}
		if names, _ := effortNames(tt); !slices.Equal(names, composer.Efforts) {
			t.Errorf("the effort strip lists %q", names)
		}
	})

	// A multi-channel model renders as a collapsible disclosure header whose
	// channel rows fold and unfold by click and keyboard, persisting across frames.
	t.Run("group folds", func(t *testing.T) {
		tt, comp, _ := modelPickerAt(t, 960, func(_ *composer.State, ctx *composer.Context) {
			ctx.Models = slices.Clone(ctx.Models)
			for i := range ctx.Models {
				if ctx.Models[i].ID == "claude-sonnet-5-5" {
					ctx.Models[i].CanonicalID = "claude-sonnet-5-5"
					ctx.Models[i].Provider = "Direct Anthropic"
				}
			}
			ctx.Models = append(ctx.Models, composer.Model{
				ID:          "openrouter/claude-sonnet-5-5",
				Name:        "Claude Sonnet 5.5",
				CanonicalID: "claude-sonnet-5-5",
				Provider:    "OpenRouter",
				Reasoning:   true,
				Family:      "anthropic",
			})
		})
		clickRest(tt, brandTile(t, tt, zh("provider_anthropic")))
		channels := []string{"Direct Anthropic", "OpenRouter"}
		state := func(when string, open bool) {
			t.Helper()
			shown := 0
			for _, name := range channels {
				if _, ok := tt.AccessByRole(ui.RoleListItem, name); ok {
					shown++
				}
			}
			want := 0
			if open {
				want = len(channels)
			}
			if header := groupHeader(t, tt, "Claude Sonnet 5.5"); header.Expanded != open || shown != want {
				t.Fatalf("%s the multi-channel group is expanded %v with %d channel rows, want expanded %v with %d: %q", when, header.Expanded, shown, open, want, tt.Texts())
			}
		}
		state("as the picker opens", false)
		// Navigate by keyboard to the disclosure header and toggle with Space and Enter.
		search, ok := tt.AccessByRole(ui.RoleTextField, zh("search"))
		if !ok {
			t.Fatalf("no search box: %q", tt.Texts())
		}
		clickRest(tt, search)
		tt.Key(0, ui.KeyDown) // Claude Haiku 5.5
		tt.Frame()
		tt.Key(0, ui.KeyDown) // Claude Opus 5.5
		tt.Frame()
		tt.Key(0, ui.KeyDown) // Claude Sonnet 5.5 disclosure
		tt.Frame()
		if role, name := focusOf(tt); role != ui.RoleDisclosure || name != "Claude Sonnet 5.5" {
			t.Fatalf("keyboard focus landed on %q (role %v), want disclosure %q", name, role, "Claude Sonnet 5.5")
		}
		tt.Key(0, ui.KeySpace)
		rest(tt)
		state("after Space on the multi-channel header", true)
		if role, name := focusOf(tt); role != ui.RoleDisclosure || name != "Claude Sonnet 5.5" {
			t.Errorf("expanding the group left focus on %q (role %v)", name, role)
		}
		tt.Key(0, ui.KeyEnter)
		rest(tt)
		state("after Enter on the multi-channel header", false)
		clickRest(tt, groupHeader(t, tt, "Claude Sonnet 5.5"))
		state("after clicking the multi-channel header", true)
		// The expanded state holds while the picker shows.
		tt.Advance(time.Second)
		tt.Frame()
		state("a second after clicking", true)
		clickRest(tt, modelRow(t, tt, "OpenRouter"))
		if comp.Model != "openrouter/claude-sonnet-5-5" {
			t.Fatalf("clicking channel row chose %q, want openrouter/claude-sonnet-5-5", comp.Model)
		}
	})

	// The top header combines Back and search above a horizontal icon-only
	// brand filter bar (28px tiles, no capability filters); single-provider
	// catalogs without roles/teams omit the redundant brand bar.
	t.Run("rail", func(t *testing.T) {
		tt, _, _ := modelPickerAt(t, 960, nil)
		tt.MoveTo(ui.Point{X: 2, Y: 2})
		rest(tt)
		panels, _ := popups(tt)
		if len(panels) != 1 {
			t.Fatalf("%d popovers, want the one panel", len(panels))
		}
		panel := panels[0].Bounds
		back, ok := tt.AccessByRole(ui.RoleButton, zh("composer_model_settings"))
		if !ok {
			t.Fatalf("no Back button %q: %q", zh("composer_model_settings"), tt.Texts())
		}
		if !near(back.Bounds.W, 28) || !near(back.Bounds.H, 28) || !inside(back.Bounds, panel) {
			t.Errorf("Back button is %v in panel %v, want 28 square inside panel", back.Bounds, panel)
		}
		search, ok := tt.AccessByRole(ui.RoleTextField, zh("search"))
		if !ok || !inside(search.Bounds, panel) || search.Bounds.X < back.Bounds.X+back.Bounds.W {
			t.Errorf("search box is %v (shown %v), want right of Back %v inside %v", search.Bounds, ok, back.Bounds, panel)
		}
		bar, ok := tt.AccessByRole(ui.RoleList, zh("provider_type"))
		if !ok || !inside(bar.Bounds, panel) || bar.Bounds.Y < search.Bounds.Y+search.Bounds.H-0.5 {
			t.Errorf("brand bar is %v (shown %v), want below search %v inside %v", bar.Bounds, ok, search.Bounds, panel)
		}
		all := brandTile(t, tt, zh("provider_all"))
		if !all.Selected || all.Description != zh("provider_all") {
			t.Errorf("the All tile is selected=%v tooltip=%q, want selected with tooltip %q", all.Selected, all.Description, zh("provider_all"))
		}
		tileNames := []string{
			zh("provider_all"), zh("provider_openai"), zh("provider_anthropic"),
			zh("provider_gemini"), zh("provider_other"), zh("composer_rail_groups"),
		}
		prevX := float32(-1)
		for _, name := range tileNames {
			tile := brandTile(t, tt, name)
			if !near(tile.Bounds.W, 28) || !near(tile.Bounds.H, 28) {
				t.Errorf("brand tile %q is %v, want 28 square", name, tile.Bounds)
			}
			if !near(tile.Bounds.Y, all.Bounds.Y) || tile.Bounds.X <= prevX {
				t.Errorf("brand tile %q at %v is not arranged left-to-right on the horizontal bar (all=%v, prevX=%v)", name, tile.Bounds, all.Bounds, prevX)
			}
			if tile.Description != name {
				t.Errorf("brand tile %q tooltip = %q, want %q", name, tile.Description, name)
			}
			prevX = tile.Bounds.X + tile.Bounds.W
		}
		for _, e := range tt.AccessAll() {
			if !inside(e.Bounds, panel) {
				continue
			}
			if e.Name == zh("provider_cap_vision") || e.Name == zh("provider_cap_image") {
				t.Errorf("the picker has a capability filter %q", e.Name)
			}
		}
		row := modelRow(t, tt, "Claude Opus 5.5")
		if row.Bounds.Y < bar.Bounds.Y+bar.Bounds.H-0.5 {
			t.Errorf("model row %v sits above brand bar %v", row.Bounds, bar.Bounds)
		}
		// Single-brand catalog with no roles/teams omits the brand bar.
		single := demoPicker(t, nil)
		if _, ok := single.AccessByRole(ui.RoleList, zh("provider_type")); ok {
			t.Errorf("single-provider picker unexpectedly showed the brand filter bar")
		}
	})

	// Clicking a brand tile filters the model list to that brand alone and
	// marks that tile selected; clicking All restores every brand.
	t.Run("family filter", func(t *testing.T) {
		tt, _, _ := modelPickerAt(t, 960, nil)
		listed := func(when string, want map[string]bool) {
			t.Helper()
			for name, shown := range want {
				if _, ok := tt.AccessByRole(ui.RoleListItem, name); ok != shown {
					t.Fatalf("%s the model %q is shown %v, want %v: %q", when, name, ok, shown, tt.Texts())
				}
			}
		}
		selected := func(when, want string) {
			t.Helper()
			for _, key := range []string{"provider_all", "provider_openai", "provider_anthropic", "provider_gemini", "provider_other"} {
				if tile := brandTile(t, tt, zh(key)); tile.Selected != (key == want) {
					t.Errorf("%s the tile %q is selected %v", when, tile.Name, tile.Selected)
				}
			}
		}
		listed("as the picker opens", map[string]bool{"GPT-5.2": true, "Claude Opus 5.5": true, "Claude Haiku 5.5": true, "Gemini 3 Pro": true, "Qwen3 Coder": true})
		selected("as the picker opens", "provider_all")
		clickRest(tt, brandTile(t, tt, zh("provider_openai")))
		listed("on OpenAI", map[string]bool{"Claude Opus 5.5": false, "Claude Haiku 5.5": false, "GPT-5.2": true, "Gemini 3 Pro": false})
		selected("on OpenAI", "provider_openai")
		clickRest(tt, brandTile(t, tt, zh("provider_anthropic")))
		listed("on Anthropic", map[string]bool{"Claude Opus 5.5": true, "Claude Sonnet 5.5": true, "Claude Haiku 5.5": true, "GPT-5.2": false})
		selected("on Anthropic", "provider_anthropic")
		clickRest(tt, brandTile(t, tt, zh("provider_gemini")))
		listed("on Gemini", map[string]bool{"Gemini 3 Pro": true, "GPT-5.2": false, "Claude Opus 5.5": false})
		selected("on Gemini", "provider_gemini")
		clickRest(tt, brandTile(t, tt, zh("provider_all")))
		listed("back on All", map[string]bool{"GPT-5.2": true, "Claude Opus 5.5": true, "Gemini 3 Pro": true, "Qwen3 Coder": true})
		selected("back on All", "provider_all")
	})

	// The chosen model row and selected brand tile use neutral gray fills
	// stronger than hover, with assistive selection state; the bottom segmented
	// effort bar marks the chosen radio checked with an active thumb.
	for _, mode := range []string{"dark", "light"} {
		t.Run("selection "+mode, func(t *testing.T) {
			tt, _, _ := modelPickerAt(t, 960, nil)
			tt.SetDark(mode == "dark")
			tt.MoveTo(ui.Point{X: 2, Y: 2})
			rest(tt)
			p := probe{t, tt}
			model, effort := modelRow(t, tt, "Claude Opus 5.5"), effortRow(t, tt, "medium")
			low := effortRow(t, tt, "low")
			tile, other := brandTile(t, tt, zh("provider_all")), brandTile(t, tt, zh("provider_openai"))
			if !model.Selected || !effort.Checked || low.Checked || !tile.Selected || other.Selected {
				t.Errorf("selection state: model=%v effort=%v low=%v tile=%v other=%v", model.Selected, effort.Checked, low.Checked, tile.Selected, other.Selected)
			}
			sonnet := modelRow(t, tt, "Claude Sonnet 5.5")
			ground := p.edge(modelRow(t, tt, "Claude Haiku 5.5"))
			if got := p.edge(sonnet); !same(got, ground) {
				t.Fatalf("resting unselected rows are filled %v and %v, want matching ground", ground, got)
			}
			// gray is how far a fill is from what is under it, which every
			// channel is alike for a neutral one.
			gray := func(what string, fill, under [3]int) int {
				t.Helper()
				d := [3]int{fill[0] - under[0], fill[1] - under[1], fill[2] - under[2]}
				far := max(d[0], -d[0])
				if max(d[0], d[1], d[2])-min(d[0], d[1], d[2]) > 3 || far < 6 {
					t.Errorf("%s is filled %v over %v, want a neutral gray", what, fill, under)
				}
				return far
			}
			// The chosen model row uses a brand primary tint stronger than hover.
			tinted := func(what string, fill, under [3]int) int {
				t.Helper()
				far := 0
				for i := range 3 {
					d := fill[i] - under[i]
					if d < 0 {
						d = -d
					}
					if d > far {
						far = d
					}
				}
				if far < 6 {
					t.Errorf("%s is filled %v over %v, want a visible selection fill", what, fill, under)
				}
				return far
			}
			chosen := tinted("the chosen model's row", p.edge(model), ground)
			at := func(e ui.AccessInfo) [3]int { return p.at(e.Bounds.X+3, e.Bounds.Y+e.Bounds.H/2) }
			gray("the chosen brand tile", at(tile), at(other))
			// Selected segmented radio thumb differs clearly from an unselected segment.
			if same(at(effort), at(low)) {
				t.Errorf("chosen effort segment %v matches unselected segment %v, want active thumb fill", at(effort), at(low))
			}
			// The row under the pointer is filled, fainter than the chosen row.
			p.hover(sonnet)
			if hovered := gray("the model row under the pointer", p.edge(sonnet), ground); hovered >= chosen {
				t.Errorf("the row under the pointer is %d from the panel and the chosen row %d: want the chosen one stronger", hovered, chosen)
			}
		})
	}

	// The team list in the Groups tab tells the chosen execution with the same
	// neutral selected fill as a model row.
	t.Run("team selection", func(t *testing.T) {
		picker, _, _ := modelPickerAt(t, 960, nil)
		picker.MoveTo(ui.Point{X: 2, Y: 2})
		rest(picker)
		want := probe{t, picker}.edge(modelRow(t, picker, "Claude Opus 5.5"))

		var team composer.Team
		tt, comp, _ := composerWith(t, 960, func(_ *composer.State, ctx *composer.Context) { team = ctx.Teams[0] })
		comp.Team, comp.Model, comp.Effort, comp.Features = "", "claude-opus-5-5", 2, nil
		comp.Refresh()
		tt.SetScale(2)
		tt.Resize(960, 680)
		tt.Frame()
		tt.Frame()
		openControls(t, tt, zh("composer_model_settings")+": ", zh("composer_settings"))
		pressButton(t, tt, "Claude Opus 5.5")
		rest(tt)
		clickRest(tt, brandTile(t, tt, zh("composer_rail_groups")))
		tt.MoveTo(ui.Point{X: 2, Y: 2})
		rest(tt)
		if tt.HasText(zh("composer_team_manage")) {
			t.Error("the team list offers management without a settings action")
		}
		clickRest(tt, modelRow(t, tt, team.Name))
		if comp.Team != team.ID {
			t.Errorf("team selection = %q, want %q", comp.Team, team.ID)
		}
		// The team title opens Models first. Returning to Groups must retain the selection.
		pressButton(t, tt, team.Name)
		rest(tt)
		modelRow(t, tt, "Claude Opus 5.5")
		clickRest(tt, brandTile(t, tt, zh("composer_rail_groups")))
		tt.MoveTo(ui.Point{X: 2, Y: 2})
		rest(tt)
		p := probe{t, tt}
		listBox, ok := tt.AccessByRole(ui.RoleList, zh("composer_model_settings"))
		if !ok {
			t.Fatalf("no groups listbox: %q", tt.Texts())
		}
		var chosen, others []ui.AccessInfo
		for _, e := range tt.AccessAll() {
			if e.Role != ui.RoleListItem || !inside(e.Bounds, listBox.Bounds) {
				continue
			}
			if e.Selected {
				chosen = append(chosen, e)
			} else {
				others = append(others, e)
			}
		}
		if len(chosen) != 1 || chosen[0].Name != team.Name {
			t.Fatalf("the group list has %d selected rows %+v and %d others: %q", len(chosen), chosen, len(others), tt.Texts())
		}
		fill := p.edge(chosen[0])
		if !same(fill, want) {
			t.Errorf("the chosen group's row is filled %v, want the picker's chosen fill %v", fill, want)
		}
	})
}

// pickerInShell is the model picker in the app's window, at its first size
// and its smallest, drawn at one and two pixels a DIP: in the first frame
// of the picker's page, with no time passed, and at rest every row is whole
// in the one popover, the models' list at its width; an effort's row of a
// clicked model chooses that model at that effort and leaves
// the popover open on its controls; and Back gives the popover its size
// again. With SAILRY_SNAPSHOTS
// set the picker is saved there in both dark and light appearances.
func pickerInShell(t *testing.T) {
	heading := i18n.In("en", "composer_effort")
	models := []string{"Claude Opus 5.5", "Claude Sonnet 5.5", "Claude Haiku 5.5"}
	for _, size := range [][2]int{{1280, 820}, {1280, 720}, {760, 820}, {760, 560}} {
		for _, scale := range []float32{1, 2} {
			t.Run(fmt.Sprintf("%dx%d at %v", size[0], size[1], scale), func(t *testing.T) {
				a := New(preview.Load())
				tt := uitest.New(a.View, size[0], size[1], scale, "en", opaque)
				t.Cleanup(tt.Close)
				tt.Frame()
				comp := a.Composer(preview.Big)
				window := ui.Rect{W: float32(size[0]), H: float32(size[1])}
				openControls(t, tt, i18n.In("en", "composer_model_settings")+": ", i18n.In("en", "composer_settings"))
				controls, _ := popups(tt)
				if len(controls) != 1 {
					t.Fatalf("%d popovers for the model controls: %q", len(controls), tt.Texts())
				}
				clickButton(t, tt, "Claude Opus 5.5") // the controls' model, which opens the picker
				pickerContained(t, tt, "as the picker opens", heading, window, models...)
				clickRest(tt, modelRow(t, tt, "Claude Sonnet 5.5"))
				pickerContained(t, tt, "after clicking a model", heading, window, models...)
				pressEffort(t, tt, "low")
				if comp.Model != "claude-sonnet-5-5" || composer.Efforts[int(comp.Effort)] != "low" {
					t.Fatalf("the effort's row chose %q at effort %v, want claude-sonnet-5-5 at low", comp.Model, comp.Effort)
				}
				if panels, _ := popups(tt); len(panels) != 1 {
					t.Fatalf("%d popovers after choosing an effort, want the one open", len(panels))
				}
				if _, ok := tt.AccessByRole(ui.RoleSlider, heading); !ok {
					t.Fatalf("the popover is not back on its controls: %q", tt.Texts())
				}
				clickButton(t, tt, "Claude Sonnet 5.5")
				rest(tt)
				pickerContained(t, tt, "at rest", heading, window, models...)
				if names, checked := effortNames(tt); !slices.Equal(names, composer.Efforts) || checked != "low" {
					t.Errorf("the effort strip lists %q with %q checked, want %q with low", names, checked, composer.Efforts)
				}
				if size == [2]int{1280, 820} && scale == 2 && os.Getenv("SAILRY_SNAPSHOTS") != "" {
					clickRest(tt, modelRow(t, tt, "Claude Opus 5.5"))
					// Changing locale remounts a MyGo window and closes its popovers.
					// Keep the English Back gesture on the original picker.
					shots := uitest.New(New(preview.Load()).View, size[0], size[1], scale, "zh-CN", opaque)
					t.Cleanup(shots.Close)
					shots.Frame()
					openControls(t, shots, zh("composer_model_settings"), zh("composer_settings"))
					clickButton(t, shots, "Claude Opus 5.5")
					for _, mode := range []string{"dark", "light"} {
						shots.SetDark(mode == "dark")
						rest(shots)
						pickerContained(t, shots, mode, zh("composer_effort"), window, models...)
						snapshot(t, shots, "composer-model-picker-zh-CN-"+mode)
					}
					shots.SetLocale("en")
					rest(shots)
					if panels, _ := popups(shots); len(panels) != 0 {
						t.Fatal("locale remount retained a stale picker")
					}
				}
				clickButton(t, tt, i18n.In("en", "composer_model_settings")) // Back
				rest(tt)
				after, _ := popups(tt)
				if len(after) != 1 || after[0].Bounds.W != controls[0].Bounds.W || after[0].Bounds.H != controls[0].Bounds.H {
					t.Errorf("the popover was %v on its controls and is %+v back on them", controls[0].Bounds, after)
				}
			})
		}
	}
}
