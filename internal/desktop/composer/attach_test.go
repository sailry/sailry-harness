package composer_test

import (
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// The composer has no file picker of its own: the attach button and the @
// picker's Attach files entry ask the window for its picker through
// AttachmentCallbacks.Pick, and are off without it or in a read-only
// conversation.
func TestAttachAsksTheWindowPicker(t *testing.T) {
	uitest.Parallel(t)
	name := i18n.In("en", "composer_attachment")
	attach := composer.Reference{ID: "attach", Kind: composer.AttachFiles, Label: "composer_attachment", Key: true, Icon: icons.Plus}
	open := func(readonly bool, callbacks *composer.AttachmentCallbacks) (*ui.Tester, *composer.State) {
		state := composer.New(preview.DemoModel)
		state.SetAttachmentCallbacks(callbacks)
		tt := trayOf(state, &owner{}, "en", func() *composer.Context {
			return &composer.Context{Readonly: readonly, References: []composer.Reference{attach}, Activity: composer.Activity{Connected: true}}
		})
		return tt, state
	}
	button := func(tt *ui.Tester) ui.AccessInfo {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no attach button: %q", tt.Texts())
		}
		return info
	}
	press := func(tt *ui.Tester) {
		b := button(tt).Bounds
		tt.ClickAt(b.Center())
		tt.Frame()
		tt.Frame()
	}

	t.Run("the button asks once and builds no dialog", func(t *testing.T) {
		asked := 0
		tt, state := open(false, &composer.AttachmentCallbacks{Pick: func() { asked++ }})
		if button(tt).Disabled {
			t.Fatal("the attach button is disabled with a window picker")
		}
		press(tt)
		if asked != 1 || len(state.Attachments) != 0 {
			t.Fatalf("the button asked %d times and attached %d files", asked, len(state.Attachments))
		}
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleDialog {
				t.Fatalf("the composer built a dialog of its own: %q", info.Name)
			}
		}
	})

	t.Run("the @ entry asks", func(t *testing.T) {
		asked := 0
		tt, state := open(false, &composer.AttachmentCallbacks{Pick: func() { asked++ }})
		if err := tt.Click(i18n.In("en", "composer")); err != nil {
			t.Fatal(err)
		}
		tt.Type("@")
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleListItem, name); !ok {
			t.Fatalf("the @ picker has no Attach files entry: %q", tt.Texts())
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if asked != 1 || state.Draft != "" {
			t.Fatalf("the entry asked %d times and left the draft %q", asked, state.Draft)
		}
	})

	t.Run("off without a window picker or in a read-only conversation", func(t *testing.T) {
		asked := 0
		for label, tt := range map[string]*ui.Tester{
			"no callbacks": first(open(false, nil)),
			"no picker":    first(open(false, &composer.AttachmentCallbacks{})),
			"read-only":    first(open(true, &composer.AttachmentCallbacks{Pick: func() { asked++ }})),
		} {
			if !button(tt).Disabled {
				t.Errorf("%s: the attach button is enabled", label)
			}
			press(tt)
		}
		if asked != 0 {
			t.Fatalf("a read-only conversation asked for the picker %d times", asked)
		}
	})
}

func first(tt *ui.Tester, _ *composer.State) *ui.Tester { return tt }

func TestAttachMenuReplacesDirectClick(t *testing.T) {
	uitest.Parallel(t)
	asked := 0
	extra := 0
	state := composer.New(preview.DemoModel)
	state.SetAttachmentCallbacks(&composer.AttachmentCallbacks{Pick: func() { asked++ }})
	tt := trayOf(state, &owner{}, "en", func() *composer.Context {
		return &composer.Context{
			AttachMenu: func(_ *ui.Context, m *kit.Menu, pickLocal func()) {
				if m.Item("Upload local files").Disabled(pickLocal == nil).Chosen() {
					pickLocal()
				}
				if m.Item("Pick from library").Chosen() {
					extra++
				}
			},
		}
	})
	tt.Frame()
	if err := tt.Click(i18n.In("en", "composer_attachment")); err != nil {
		t.Fatal(err)
	}
	if asked != 0 {
		t.Fatalf("clicking + with AttachMenu called Pick directly (%d times)", asked)
	}
	if err := tt.Click("Upload local files"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if asked != 1 || extra != 0 {
		t.Fatalf("menu local upload: asked=%d extra=%d, want 1, 0", asked, extra)
	}
}

func TestToolbarPressSurvivesUnrelatedRefresh(t *testing.T) {
	uitest.Parallel(t)
	for _, button := range []string{"composer_attachment", "composer_permission_smart", "composer_long_task"} {
		t.Run(button, func(t *testing.T) {
			state := composer.New("a")
			state.Permission = composer.SmartAccess
			calls := 0
			state.SetAttachmentCallbacks(&composer.AttachmentCallbacks{Pick: func() { t.Error("used previous picker") }})
			ctx := &composer.Context{Models: []composer.Model{{ID: "a", Name: "A"}}, LongTaskMode: new(false)}
			tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			settle(tt)
			role := ui.RoleButton
			if button == "composer_permission_smart" {
				role = ui.RoleMenuButton
			}
			b, ok := tt.AccessByRole(role, i18n.In("en", button))
			if !ok || b.Disabled {
				t.Fatal("missing active control")
			}
			at := b.Bounds.Center()
			tt.Press(at, 0)
			state.SetAttachmentCallbacks(&composer.AttachmentCallbacks{Pick: func() { calls++ }})
			state.Refresh()
			tt.Frame()
			tt.Release(at)
			settle(tt)
			switch button {
			case "composer_attachment":
				if calls != 1 {
					t.Fatalf("expected one call to current picker, got %d", calls)
				}
				ctx.Readonly = true
				state.Refresh(composer.ToolbarPart)
				tt.Frame()
				if b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", button)); !ok || !b.Disabled {
					t.Fatal("attachment action still enabled in read-only mode")
				}
			case "composer_permission_smart":
				if !tt.HasText(i18n.In("en", "composer_permission_full")) {
					t.Fatal("permission press lost")
				}
			case "composer_long_task":
				if !*ctx.LongTaskMode {
					t.Fatal("long task press lost")
				}
			}
		})
	}
}
