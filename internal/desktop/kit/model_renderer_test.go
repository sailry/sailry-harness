//go:build !mygo1

package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestReplacementPickerRoutesAndValidates(t *testing.T) {
	var w ModelSelectionWindow
	open := true
	var locked, picked, speed, role, team string
	hooks := &ModelPickerHooks{OnLockedClick: func(_ *ui.Context, m ModelOption) { locked = m.ID }}
	var epoch uint64
	hooks.SetSelectionEpoch(func() uint64 { return epoch })
	models := []ModelOption{
		{ID: "one", BadgeTooltipLocales: map[string]string{"en": "Price"}, Efforts: []string{"high"}, SpeedOptions: []ModelFeatureOption{{ID: "fast"}}},
		{ID: "locked", Locked: true}, {ID: "image", Kind: ModelKindImage},
	}
	var view ModelPickerView
	w.Renderer = func(c *ui.Context, v ModelPickerView) bool { view = v; ui.Text(c, "Alternate"); return true }
	tt := ui.NewTester(func(c *ui.Context) {
		w.BeginFrame(c, "page", "draft", hooks)
		defer w.FinishFrame()
		RenderModelPicker(c, &open, ModelSelectProps{
			SelectionOwner: "dialog", Placement: "form", Hooks: hooks, Model: "one", Models: models,
			OnChange: func(id, effort string) { picked = id + effort }, OnSpeedChange: func(s string) { speed = s },
			Roles: []RoleOption{{ID: "r"}}, Teams: []TeamOption{{ID: "t"}},
			OnSelectRole: func(id string) { role = id }, OnSelectTeam: func(id string) { team = id },
		})
	}, 320, 240)
	tt.Frame()
	if !tt.HasText("Alternate") || view.Owner != "dialog" || len(view.Models) != 2 {
		t.Fatal("replacement missing or unfiltered")
	}
	view.Models[0].BadgeTooltipLocales["en"] = "changed"
	if models[0].BadgeTooltipLocales["en"] != "Price" {
		t.Fatal("renderer mutated model tooltip")
	}
	view.Models[0].Efforts[0] = "other"
	view.Models[0].SpeedOptions[0].ID = "bogus"
	view.Models[1].Locked = false
	view.Choose("one", "other", false)
	view.Choose("locked", "", true)
	view.Choose("image", "", true)
	view.Choose("", "", true)
	view.ChooseTeam("missing")
	view.ChooseRole("missing")
	view.SetSpeed("bogus")
	if !open || picked != "" || speed != "" || locked != "locked" || role != "" || team != "" {
		t.Fatal("catalog or lock bypassed")
	}
	old := view
	tt.Frame()
	old.Choose("one", "high", true)
	if !open || picked != "" {
		t.Fatal("previous render changed the selection")
	}
	view.SetSpeed("fast")
	view.ChooseRole("r")
	view.ChooseTeam("t")
	view.Choose("one", "high", false)
	if picked != "onehigh" || speed != "fast" || role != "r" || team != "t" {
		t.Fatal("valid choice not delivered")
	}
	epoch++
	view.Choose("one", "", true)
	if picked != "onehigh" {
		t.Fatal("old account accepted")
	}
	tt.Frame()
	if open || view.Context.Err() == nil {
		t.Fatal("selection not retired")
	}
}

func TestPickerRendererReplacesFormsAndMenus(t *testing.T) {
	var w ModelSelectionWindow
	picked := ""
	use := true
	w.Renderer = func(c *ui.Context, v ModelPickerView) bool {
		if !use {
			return false
		}
		ui.ButtonBase(c).Label("Custom").Size(110, 32).OnClick(func() { v.Choose(v.Models[0].ID, "", true) })
		return true
	}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		w.BeginFrame(c, "page", "draft", nil)
		defer w.FinishFrame()
		change := func(id, _ string) { picked = id }
		ui.Column(c).Fill().Children(func() {
			ModelSelect(c, ModelSelectProps{Label: "Model", Models: []ModelOption{{ID: "chat", Name: "Chat"}}, OnChange: change})
			options := MenuOptions{}
			options.SetModelPicker(ModelKindVideo, "", func() ModelSelectProps {
				return ModelSelectProps{Models: []ModelOption{{ID: "video", Kind: ModelKindVideo}}, OnChange: change}
			})
			MenuButton(c, "movies", func(b ui.Element) { b.Size(120, 40).Label("Video") }, func(m *Menu) { m.Item("Default video").Chosen() }, options)
		})
	}, 500, 500)
	click := func(role ui.Role, name string) {
		t.Helper()
		b, ok := tt.AccessByRole(role, name)
		if !ok {
			t.Fatalf("missing %s: %v", name, tt.Texts())
		}
		tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		tt.Advance(350 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	click(ui.RoleButton, "Model")
	click(ui.RoleButton, "Custom")
	if picked != "chat" {
		t.Fatal("form update lost")
	}
	click(ui.RoleMenuButton, "Video")
	click(ui.RoleButton, "Custom")
	if picked != "video" || w.current != nil {
		t.Fatal("menu did not commit and close")
	}
	use = false
	click(ui.RoleButton, "Model")
	click(ui.RoleOption, "Chat")
	if picked != "chat" {
		t.Fatal("fallback missing")
	}
}
