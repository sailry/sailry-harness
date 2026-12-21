package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

func TestModelPickerHooksAndMetadata(t *testing.T) {
	catalog := i18n.New()
	var lockedClicked string
	selectedID := ""
	st := &ModelPickerState{}
	hooks := &ModelPickerHooks{
		HeaderSlot: func(c *ui.Context, ctx ModelPickerSlotContext) {
			ui.Text("Signed in as Alice")
		},
		FooterSlot: func(c *ui.Context, ctx ModelPickerSlotContext) {
			ui.Text("Manage Cloud Models")
		},
		OnLockedClick: func(_ *ui.Context, opt ModelOption) {
			lockedClicked = opt.ID
		},
	}
	models := []ModelOption{
		{ID: "wb-pro", Name: "WorkBuddy Pro", Brand: "workbuddy", Provider: "Cloud", Badge: "Pro", Priority: 100},
		{ID: "wb-max", Name: "WorkBuddy Max", Brand: "workbuddy", Provider: "Cloud", Badge: "Max", Locked: true, Priority: 100},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		ui.Dynamic(func() {
			ModelPickerPanel(c, st, ModelPickerPanelProps{
				Label:     "Models",
				Models:    models,
				Hooks:     hooks,
				Placement: "composer",
				OnSelectModel: func(id, _ string, _ bool) {
					selectedID = id
				},
			})
		})
	}, 360, 480)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Signed in as Alice") || !tt.HasText("Manage Cloud Models") || !tt.HasText("Pro") {
		t.Fatalf("expected header, footer, and badge texts, got: %q", tt.Texts())
	}
	tt.Click("WorkBuddy Max")
	tt.Frame()
	if lockedClicked != "wb-max" || selectedID != "" {
		t.Fatalf("expected locked model click to invoke OnLockedClick without selecting: locked=%q selected=%q", lockedClicked, selectedID)
	}

	// Empty state slot test.
	emptyRendered := false
	ttEmpty := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		ui.Dynamic(func() {
			ModelPickerPanel(c, &ModelPickerState{}, ModelPickerPanelProps{
				Label: "Models",
				Hooks: &ModelPickerHooks{
					EmptySlot: func(c *ui.Context, ctx ModelPickerSlotContext) bool {
						emptyRendered = !ctx.HasModels
						ui.Text("Sign in to load cloud models")
						return true
					},
				},
			})
		})
	}, 360, 300)
	t.Cleanup(ttEmpty.Close)
	ttEmpty.SetLocale("en")
	ttEmpty.Frame()
	if !emptyRendered || !ttEmpty.HasText("Sign in to load cloud models") {
		t.Fatalf("expected EmptySlot to render custom sign-in state: %q", ttEmpty.Texts())
	}
}
