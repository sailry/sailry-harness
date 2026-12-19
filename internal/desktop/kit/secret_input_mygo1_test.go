//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSecretInputReveal(t *testing.T) {
	for _, sample := range []struct {
		name, locale string
		mode         theme.Mode
		width        float32
	}{
		{"light-English", "en", theme.Light, 300},
		{"dark-Chinese", "zh-CN", theme.Dark, 220},
	} {
		t.Run(sample.name, func(t *testing.T) {
			value, shown := ui.NewSignal("sk-test-credential"), ui.NewSignal(false)
			edited, submitted := false, false
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", sample.mode)
				ui.Column().Style(style.Size(style.Fill), style.Padding(20)).Children(func() {
					ui.Column().Style(style.Width(sample.width)).Children(func() {
						input := SecretInput(c, value, shown, SecretInputProps{
							Label: "Credential", Placeholder: "Enter credential",
						})
						input.OnChange(func() { edited = true })
						input.OnSubmit(func() { submitted = true })
					})
				})
			}, 380, 160, sample.locale)
			t.Cleanup(tt.Close)
			field := secretInputAccess(t, tt, ui.RoleTextField, "Credential")
			if !field.Password || field.Value != "" || field.Placeholder != "Enter credential" || tt.HasText(value.Peek()) {
				t.Fatalf("credential is not masked by default: %+v", field)
			}
			show, hide := i18n.In(sample.locale, "mcp_show_secret"), i18n.In(sample.locale, "mcp_hide_secret")
			eye := secretInputAccess(t, tt, ui.RoleButton, show)
			secretInputEyeInside(t, field.Bounds, eye.Bounds)

			// The returned element keeps native edits and submission while masked.
			tt.ClickAt(ui.Point{X: field.Bounds.X + 12, Y: field.Bounds.Y + field.Bounds.H/2})
			tt.Command("selectAll")
			tt.Type("replacement-credential")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			field = secretInputAccess(t, tt, ui.RoleTextField, "Credential")
			if value.Peek() != "replacement-credential" || !edited || !submitted || !field.Password || field.Value != "" || tt.HasText(value.Peek()) {
				t.Fatalf("masked input lost native editing: value=%q edited=%v submitted=%v field=%+v", value.Peek(), edited, submitted, field)
			}

			tt.ClickAt(eye.Bounds.Center())
			tt.Frame()
			field = secretInputAccess(t, tt, ui.RoleTextField, "Credential")
			if !shown.Peek() || field.Password || field.Value != value.Peek() || !field.Focused {
				t.Fatalf("reveal did not show the credential and preserve input focus: shown=%v field=%+v", shown.Peek(), field)
			}
			eye = secretInputAccess(t, tt, ui.RoleButton, hide)
			secretInputEyeInside(t, field.Bounds, eye.Bounds)
			tt.ClickAt(eye.Bounds.Center())
			tt.Frame()
			field = secretInputAccess(t, tt, ui.RoleTextField, "Credential")
			if shown.Peek() || !field.Password || field.Value != "" || tt.HasText(value.Peek()) {
				t.Fatalf("hide left the credential exposed: shown=%v field=%+v", shown.Peek(), field)
			}
			secretInputAccess(t, tt, ui.RoleButton, show)
			if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
				t.Fatalf("untracked %v, owned writes %v", tt.Untracked(), tt.OwnedWrites())
			}
		})
	}
}

func TestSecretInputDisabled(t *testing.T) {
	value, shown, disabled := ui.NewSignal("stored-credential"), ui.NewSignal(false), ui.NewSignal(false)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Padding(20)).Children(func() {
			ui.DynamicOn(disabled.Get, func(off bool) {
				SecretInput(c, value, shown, SecretInputProps{Label: "Credential", Disabled: off})
			})
		})
	}, 380, 160, "en")
	t.Cleanup(tt.Close)
	field := secretInputAccess(t, tt, ui.RoleTextField, "Credential")
	tt.ClickAt(ui.Point{X: field.Bounds.X + 12, Y: field.Bounds.Y + field.Bounds.H/2})
	disabled.Set(true)
	tt.Frame()
	field = secretInputAccess(t, tt, ui.RoleTextField, "Credential")
	eye := secretInputAccess(t, tt, ui.RoleButton, i18n.In("en", "mcp_show_secret"))
	if !field.Disabled || !eye.Disabled {
		t.Fatalf("disabled credential left an active control: field=%+v eye=%+v", field, eye)
	}
	tt.Type("blocked")
	tt.ClickAt(eye.Bounds.Center())
	tt.Frame()
	if value.Peek() != "stored-credential" || shown.Peek() {
		t.Fatalf("disabled credential changed: value=%q shown=%v", value.Peek(), shown.Peek())
	}
}

func TestSecretInputEyeScrollsWithInput(t *testing.T) {
	value, shown := ui.NewSignal("stored-credential"), ui.NewSignal(false)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.ScrollView().Style(style.Size(style.Fill)).Children(func() {
			ui.Column().Style(style.Padding(20)).Children(func() {
				SecretInput(c, value, shown, SecretInputProps{Label: "Credential"})
				ui.Box().Style(style.Height(600))
			})
		})
	}, 380, 160, "en")
	t.Cleanup(tt.Close)
	show := i18n.In("en", "mcp_show_secret")
	field := secretInputAccess(t, tt, ui.RoleTextField, "Credential")
	eye := secretInputAccess(t, tt, ui.RoleButton, show)
	secretInputEyeInside(t, field.Bounds, eye.Bounds)
	tt.Scroll(ui.Point{X: 100, Y: 80}, 0, 500)
	tt.Frame()
	field = secretInputAccess(t, tt, ui.RoleTextField, "Credential")
	if !field.Offscreen {
		t.Fatalf("fixture did not scroll the credential offscreen: %+v", field)
	}
	if eye, ok := tt.AccessByRole(ui.RoleButton, show); ok && !eye.Offscreen {
		t.Fatalf("credential eye stayed visible after its input scrolled away: %+v", eye)
	}
}

func secretInputAccess(t *testing.T, tt *ui.Tester, role ui.AccessRole, name string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("missing credential control %q: %+v", name, tt.AccessAll())
	}
	return info
}

func secretInputEyeInside(t *testing.T, input, eye ui.Rect) {
	t.Helper()
	if eye.W <= 0 || eye.H <= 0 || eye.X < input.X || eye.Y < input.Y || eye.X+eye.W > input.X+input.W || eye.Y+eye.H > input.Y+input.H {
		t.Fatalf("credential eye is outside its input: input=%+v eye=%+v", input, eye)
	}
	if gap := input.X + input.W - eye.X - eye.W; gap < 1 || gap > 8 {
		t.Fatalf("credential eye is not at the trailing edge: gap=%v input=%+v eye=%+v", gap, input, eye)
	}
}
