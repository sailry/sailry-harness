//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestKitButtonStates(t *testing.T) {
	presses := 0
	enabled := ui.NewSignal(false)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Padding(20), style.Align(style.Start), style.Gap(6)).Children(func() {
			icon := IconButtonHintPlaced(c, icons.Eye, "Inspect", "F5", 32, true, Bottom).OnClick(func() { presses++ })
			ShortcutBadge(c, icon, "5")
			Primary(c, "Apply", true).Disabled(func() bool { return !enabled.Get() }).OnClick(func() { presses++ }).Children(func() {
				ui.Text("Apply")
			})
			SecondaryIcon(c, icons.Eye, "Preview")
			Tags(c, "New", "", "12+")
			IconBadge(c, icons.Eye, "Ready", Positive)
			StatusDot(c, Positive, "Connected")
		})
	}, 340, 300, "en")
	t.Cleanup(tt.Close)
	icon, ok := tt.AccessByRole(ui.RoleButton, "Inspect")
	if !ok || icon.Bounds.W != 32 || icon.Bounds.H != 32 || icon.Description != "Inspect F5" {
		t.Fatalf("icon button: %+v", icon)
	}
	apply, ok := tt.AccessByRole(ui.RoleButton, "Apply")
	if !ok || !apply.Disabled || apply.Bounds.H != 32 {
		t.Fatalf("primary button: %+v", apply)
	}
	tt.ClickAt(apply.Bounds.Center())
	tt.ClickAt(ui.Point{X: icon.Bounds.X + 29, Y: icon.Bounds.Y + 4})
	tt.Frame()
	if presses != 1 || !tt.HasExactText("12+") || !tt.HasExactText("Ready") || !tt.HasExactText("Preview") {
		t.Fatalf("presses %d, texts %q", presses, tt.Texts())
	}
	enabled.Set(true)
	tt.Frame()
	tt.ClickAt(apply.Bounds.Center())
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if presses != 3 || len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatalf("presses %d, owned writes %v, untracked %v", presses, tt.OwnedWrites(), tt.Untracked())
	}
}
