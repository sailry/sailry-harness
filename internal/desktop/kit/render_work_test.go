//go:build !mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestThemePaintSleepsOutsideClip(t *testing.T) {
	layer := theme.Effect{Kind: theme.Petals, Size: 4, Duration: 6, Count: 8, Opacity: .5, Color: theme.Color{OK: true, V: ui.RGB(169, 149, 121)}}
	y := float32(0)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(pt *ui.Painter, r ui.Rect) {
			r.Y = y
			paintEffects(pt, r, []theme.Effect{layer})
		})
	}, 192, 112)
	for _, tc := range []struct {
		y      float32
		kind   theme.Kind
		motion bool
	}{
		{0, theme.Petals, true}, {122, theme.Petals, false}, {114, theme.Pulse, true}, {0, theme.Sheen, false}, {0, theme.Petals, true},
	} {
		y, layer.Kind = tc.y, tc.kind
		tt.Frame()
		tt.Frame()
		if tt.FramePending() != tc.motion {
			t.Fatalf("offset %g, kind %s: want motion %v", y, layer.Kind, tc.motion)
		}
	}
}

func BenchmarkThemePaint(b *testing.B) {
	for _, name := range []string{"petals", "clipped", "opaque-pane", "translucent-pane"} {
		b.Run(name, func(b *testing.B) {
			layers := []theme.Effect{{Kind: theme.Petals, Count: 64, Size: 4, Duration: 6, Opacity: 0.5, Color: theme.Color{OK: true, V: ui.RGB(169, 149, 121)}}}
			tt := ui.NewTester(func(c *ui.Context) {
				el := ui.Box(c).Fill()
				switch name {
				case "opaque-pane", "translucent-pane":
					fill := ui.RGB(35, 45, 65)
					if name == "translucent-pane" {
						fill = fill.Alpha(.7)
					}
					Pane(c, el, fill, true, 8)
				default:
					el.Draw(func(pt *ui.Painter, r ui.Rect) {
						if name == "clipped" {
							r.Y += r.H + 10
						}
						paintEffects(pt, r, layers)
					})
				}
			}, 192, 112)
			tt.Frame()
			b.ReportAllocs()
			for b.Loop() {
				tt.Frame()
			}
		})
	}
}
