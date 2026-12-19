//go:build mygo1

package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Sample the straight top edge and clear inset above each column's controls.
// Distinct container and window opacities catch a separate sidebar material.
func TestWorkspacePaneColors(t *testing.T) {
	const width = 1440
	a, tt := conversationLayoutFixture(t, width)
	a.PanelOpen = true
	a.Surfaces.Main, a.Surfaces.Sidebar = 0.82, 0.55
	a.Notify()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		a.Mode = theme.System
		a.Notify()
		for _, scheme := range []string{"", "ocean"} {
			a.ColorScheme = scheme
			a.Notify()
			p := theme.SchemeLook(scheme, dark)
			border := p.WorkspaceBorder()
			for _, vibrant := range []bool{false, true} {
				tt.SetVibrancy(vibrant)
				still(tt)
				img := tt.Image()
				nav := RailWidth + 60
				bg := img.RGBAAt(nav, HeaderHeight+4)
				if !vibrant && (bg.R != p.Sidebar.R || bg.G != p.Sidebar.G || bg.B != p.Sidebar.B) {
					t.Fatalf("sidebar fill %v, want %v", bg, p.Sidebar)
				}
				for _, x := range []int{nav, nav + NavWidth + cardGap, width - cardGap - int(a.PanelWidth) + 60} {
					if got := img.RGBAAt(x, HeaderHeight+4); got != bg {
						t.Fatalf("dark=%v scheme=%q vibrancy=%v column at %d has fill %v, sidebar %v", dark, scheme, vibrant, x, got, bg)
					}
					line := img.RGBAAt(x, HeaderHeight)
					if p.Dark && p.Variant == nil {
						if line != img.RGBAAt(nav, HeaderHeight) || line.R <= bg.R || line.G <= bg.G || line.B <= bg.B {
							t.Fatalf("column at %d has inconsistent upper rim %v over %v", x, line, bg)
						}
					} else if !p.Dark && p.Variant == nil {
						if line != bg {
							t.Fatalf("column at %d has an extra edge %v over %v", x, line, bg)
						}
					} else if border.A == 255 && (line.R != border.R || line.G != border.G || line.B != border.B) {
						t.Fatalf("column at %d has border %v, want divider color %v", x, line, border)
					}
				}
			}
		}
	}
}
