//go:build !mygo1

package controls_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
)

var _ func(*ui.Context, any, string, string, *bool, bool) bool = controls.FormSwitch

func TestFormSwitchTogglesAndRespectsDisabled(t *testing.T) {
	on := false
	disabledOn := true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
			controls.FormSwitch(c, "enabled", "Enable channel", "Receive external messages", &on, false)
			controls.FormSwitch(c, "locked", "Locked toggle", "", &disabledOn, true)
		})
	}, 420, 240)
	tt.Frame()
	if !tt.HasText("Enable channel") || !tt.HasText("Receive external messages") || !tt.HasText("Locked toggle") {
		t.Fatalf("missing FormSwitch text: %q", tt.Texts())
	}
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Enable channel")
	if !ok {
		t.Fatal("missing switch accessibility node for Enable channel")
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	if !on {
		t.Fatal("FormSwitch did not toggle enabled switch to true")
	}
	if locked, ok := tt.AccessByRole(ui.RoleSwitch, "Locked toggle"); ok {
		tt.ClickAt(locked.Bounds.X+locked.Bounds.W/2, locked.Bounds.Y+locked.Bounds.H/2)
		tt.Frame()
	}
	if !disabledOn {
		t.Fatal("disabled FormSwitch changed state on click")
	}
}
