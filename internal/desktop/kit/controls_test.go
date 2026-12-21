package kit

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestShortcutBadgeUpdatesOnMountedButton(t *testing.T) {
	label := ui.NewSignal("5")
	presses := 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		button := IconButton(c, icons.Eye, "Inspect", 32, false).OnClick(func() { presses++ })
		button.Children(func() {
			ui.Dynamic(func() { ShortcutBadge(c, button, label.Get()) })
		})
	}, 160, 80, "en")
	t.Cleanup(tt.Close)
	if !tt.HasExactText("5") {
		t.Fatalf("initial shortcut missing: %q", tt.Texts())
	}
	label.Set("6")
	tt.Frame()
	if tt.HasExactText("5") || !tt.HasExactText("6") {
		t.Fatalf("shortcut was not replaced: %q", tt.Texts())
	}
	button, ok := tt.AccessByRole(ui.RoleButton, "Inspect")
	if !ok || button.Bounds.W != 32 || button.Bounds.H != 32 {
		t.Fatalf("button geometry changed: %+v", button)
	}
	tt.ClickAt(ui.Point{X: button.Bounds.X + 29, Y: button.Bounds.Y + 4})
	label.Set("")
	tt.Frame()
	if presses != 1 || tt.HasExactText("6") {
		t.Fatalf("presses %d, remaining texts %q", presses, tt.Texts())
	}
}

func TestPaletteBundleReusedAcrossRemounts(t *testing.T) {
	var builds []bool
	look := theme.Bundle(func(p *theme.Palette) style.Attr {
		builds = append(builds, p.Dark)
		return style.Of(style.Background(p.Background), style.TextColor(p.Foreground))
	})
	key := ui.NewSignal(0)
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.System)
		ui.Dynamic(func() { ui.Box().Key(key.Get()).Style(style.Size(32), look(c)) })
	}, 64, 64, 1, "en", uitest.Quiet)
	defer tt.Close()
	for i, night := range []bool{false, true, false} {
		tt.SetDark(night)
		tt.Frame()
		if len(builds) != i+1 || builds[i] != night {
			t.Fatalf("mounted theme dark=%t, builds=%v", night, builds)
		}
		for j := range 64 {
			key.Set(1 + i*64 + j)
			tt.Frame()
		}
		if len(builds) != i+1 {
			t.Fatalf("rebuilt unchanged palette on remount: %v", builds)
		}
	}
	uitest.CheckSignals(t, tt)
}

func TestGhostStylesFollowMountedTheme(t *testing.T) {
	var normal, selected ui.Element
	presses := 0
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.System)
		ui.Row().Style(style.Padding(8), style.Gap(8)).Children(func() {
			normal = Ghost(c, "Normal", false).Style(style.Size(32)).OnClick(func() { presses++ })
			selected = Ghost(c, "Selected", true).Style(style.Size(32))
		})
	}, 112, 56, 1, "en", uitest.Quiet)
	defer tt.Close()
	var light, dark uint8
	for _, night := range []bool{false, true, false} {
		tt.SetDark(night)
		tt.MoveTo(ui.Point{X: 100, Y: 48})
		im := tt.Image()
		base, fill := im.RGBAAt(24, 24), im.RGBAAt(64, 24)
		if !normal.Valid() || !selected.Valid() || base == fill || base != im.RGBAAt(100, 48) {
			t.Fatalf("dark=%v: normal=%v selected=%v", night, base, fill)
		}
		if night {
			dark = fill.R
		} else {
			light = fill.R
		}
		tt.MoveTo(normal.LayoutBounds().Center())
		if tt.Image().RGBAAt(24, 24) == base {
			t.Fatalf("dark=%v: hover did not repaint", night)
		}
		tt.ClickAt(normal.LayoutBounds().Center())
	}
	if light <= dark || presses != 3 {
		t.Fatalf("selected light=%d dark=%d, presses=%d", light, dark, presses)
	}
}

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
