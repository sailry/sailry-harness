package composer

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOptionsSettingsPermissionNavigation(t *testing.T) {
	uitest.Parallel(t)
	state := New("")
	state.settings = true
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Padding(16)).Children(func() {
			ui.Dynamic(func() { state.settingsButton(c, &Context{}, nil) })
		})
	}, 640, 480, "en")
	click := func(key string) {
		t.Helper()
		name := i18n.In("en", key)
		button, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || button.Disabled {
			t.Fatalf("missing choice %q: %q", name, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
		tt.Frame()
	}
	click("composer_permission_ask")
	if state.page != settingsPermission || !state.settings {
		t.Fatal("permission page did not open")
	}
	click("composer_permission_full")
	if state.page != settingsMain || !state.settings || state.Permission != FullAccess || !tt.HasText(i18n.In("en", "composer_permission_full")) {
		t.Fatalf("permission choice did not update the settings page: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.settings {
		t.Fatal("Escape left settings open")
	}
}
