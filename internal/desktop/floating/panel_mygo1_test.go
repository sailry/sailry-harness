//go:build mygo1

package floating

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestPanelFollowsAppearanceAndPreferences(t *testing.T) {
	mounts := 0
	tt := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		theme.Apply(c, "", theme.System)
		ui.Column().Style(style.Size(style.Fill), style.Padding(16), style.Background(style.Hex("#808080"))).Children(func() {
			Panel(c, ui.Box().Style(style.Size(80, 48)))
		})
	}, 112, 80)
	t.Cleanup(tt.Close)
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		sample := func(prefs ui.Preferences) (body, edge uint8) {
			t.Helper()
			tt.SetPreferences(prefs)
			tt.Frame()
			im := tt.Image()
			body, edge = im.RGBAAt(56, 40).R, im.RGBAAt(56, 16).R
			if dark != (body < 128) || dark != (edge > body) || body == edge || im.RGBAAt(56, 66).R >= 128 {
				t.Fatalf("dark=%v prefs=%+v: body=%d edge=%d shadow=%d", dark, prefs, body, edge, im.RGBAAt(56, 66).R)
			}
			return body, edge
		}
		normal, rim := sample(ui.Preferences{})
		reduced, _ := sample(ui.Preferences{ReduceTransparency: true})
		if reduced == normal {
			t.Fatalf("dark=%v: reduced transparency did not remove frost", dark)
		}
		strong, edge := sample(ui.Preferences{HighContrast: true})
		if strong != reduced || edge == rim || dark != (edge > rim) {
			t.Fatalf("dark=%v: high contrast fill/rim %d/%d, opaque fill %d, normal rim %d", dark, strong, edge, reduced, rim)
		}
		if body, edge := sample(ui.Preferences{}); body != normal || edge != rim {
			t.Fatalf("dark=%v: restored %d/%d, want %d/%d", dark, body, edge, normal, rim)
		}
	}
	if mounts != 1 {
		t.Fatalf("mounted %d times", mounts)
	}
}

func TestPanelInheritsCustomPopoverText(t *testing.T) {
	variant := func(ink string) *theme.Variant {
		return &theme.Variant{Theme: theme.Config{Colors: map[string]theme.Color{
			"popover.foreground": {V: style.Hex(ink), OK: true},
		}}}
	}
	pkg := &theme.Package{ID: "panel-test", Light: variant("#ff0000"), Dark: variant("#00ff00")}
	previous := theme.Packages()
	theme.SetInstalled([]*theme.Package{pkg})
	t.Cleanup(func() { theme.SetInstalled(previous[1:]) })
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, pkg.ID, theme.System)
		Panel(c, ui.Column().Style(style.Size(96, 64), style.Padding(12))).Children(func() {
			ui.Text("M").Style(style.FontSize(24))
		})
	}, 96, 64)
	t.Cleanup(tt.Close)
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		im := tt.Image()
		var peak int
		for y := 12; y < 52; y++ {
			for x := 12; x < 60; x++ {
				px := im.RGBAAt(x, y)
				delta := int(px.R) - int(px.G)
				if dark {
					delta = -delta
				}
				peak = max(peak, delta)
			}
		}
		if peak < 180 {
			t.Errorf("dark=%v: missing custom popover text, strongest channel difference %d", dark, peak)
		}
	}
}
