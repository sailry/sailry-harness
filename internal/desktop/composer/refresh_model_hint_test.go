package composer_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestModelHintKeepsCurrentAction(t *testing.T) {
	uitest.Parallel(t)
	for _, mode := range []struct {
		name                    string
		profile, inline, hidden bool
	}{
		{"empty", false, false, false}, {"inline", false, true, false},
		{"profile_empty", true, false, false}, {"profile_inline", true, true, false},
		{"hidden", false, true, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			state := composer.New("demo")
			ctx := &composer.Context{Activity: composer.Activity{Connected: true}, MaxWidth: 700, SingleModel: mode.profile, HideModelPicker: mode.hidden, ProfileModels: composer.ProfileModelsEmpty}
			label := i18n.In("en", "composer_select_model")
			if mode.profile {
				label = i18n.In("en", "composer_no_model")
			}
			if mode.inline {
				ctx.Models = []composer.Model{{ID: "demo", Name: "Demo"}}
				label = "Choose a model"
			}
			called := 0
			publish := func(version int) {
				action := func() { called = version }
				if mode.inline {
					ctx.Notice = &composer.TrayNotice{Text: "This Bot needs a model", ActionLabel: label, OnAction: action, Warning: true, ModelHint: true}
				} else {
					ctx.SelectModel = action
				}
			}
			publish(1)
			tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			settle(tt)
			btn, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok {
				t.Fatalf("no button %q in %q", label, tt.Texts())
			}
			at := btn.Bounds.Center()
			tt.Press(at, 0)
			publish(2)
			state.Refresh(composer.ToolbarPart, composer.NoticePart)
			tt.Frame()
			tt.Release(at)
			settle(tt)
			if called != 2 {
				t.Fatalf("lost model press or stale callback: %d", called)
			}
			ctx.Notice, ctx.SelectModel = nil, nil
			state.Refresh(composer.ToolbarPart, composer.NoticePart)
			settle(tt)
			if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
				t.Fatal("withdrawn action still visible")
			}
		})
	}
}
