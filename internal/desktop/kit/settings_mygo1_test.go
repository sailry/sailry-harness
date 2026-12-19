//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSettingsRowBindings(t *testing.T) {
	on, disabled, mode := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(0)
	var switches, segments int
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		SettingsPage(c, "settings", PageWidth, "Settings", "", func() {
			Group(c, "group", "General", "", nil, func() {
				Card(c, func() {
					SwitchRow(c, "enabled", "Enabled", "", on).OnChange(func() { switches++ })
					SegmentedRow(c, "mode", "Mode", "", mode, "First", "Second").OnChange(func() { segments++ })
				})
				FormSwitch(c, "disabled", "Disabled", "Read only", disabled, true).OnChange(func() { switches++ })
			})
		})
	}, 640, 480, "en")
	t.Cleanup(tt.Close)
	click := func(role ui.AccessRole, label string) {
		t.Helper()
		x, ok := tt.AccessByRole(role, label)
		if !ok || x.Offscreen {
			t.Fatalf("missing %q in %q", label, tt.Texts())
		}
		tt.ClickAt(x.Bounds.Center())
		tt.Frame()
	}
	click(ui.RoleSwitch, "Enabled")
	click(ui.RoleSwitch, "Disabled")
	click(ui.RoleRadio, "Second")
	if !on.Peek() || disabled.Peek() || mode.Peek() != 1 || switches != 1 || segments != 1 {
		t.Fatalf("on=%v disabled=%v mode=%d switches=%d segments=%d", on.Peek(), disabled.Peek(), mode.Peek(), switches, segments)
	}
	on.Set(false)
	mode.Set(0)
	tt.Frame()
	if x, _ := tt.AccessByRole(ui.RoleSwitch, "Enabled"); x.Checked || switches != 1 || segments != 1 {
		t.Fatal("programmatic changes must sync state without firing the user's callbacks")
	}
}
