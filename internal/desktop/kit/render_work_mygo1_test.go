//go:build mygo1

package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestThemePaintSleepsOutsideClip(t *testing.T) {
	layer := theme.Effect{Kind: theme.Petals, Size: 4, Duration: 6, Count: 8, Opacity: .5, Color: theme.Color{OK: true, V: s.RGB(169, 149, 121)}}
	var y float32
	var el ui.Element
	tt := ui.NewTester(func() {
		el = ui.Box().Style(s.Size(s.Fill)).Draw(func(pt *ui.Painter, r ui.Rect) {
			r.Y = y
			paintEffects(pt, r, []theme.Effect{layer})
		})
	}, 192, 112)
	t.Cleanup(tt.Close)
	for _, tc := range []struct {
		y      float32
		kind   theme.Kind
		motion bool
	}{
		{0, theme.Petals, true}, {122, theme.Petals, false}, {114, theme.Pulse, true}, {0, theme.Sheen, false}, {0, theme.Petals, true},
	} {
		y, layer.Kind = tc.y, tc.kind
		el.Repaint()
		tt.Frame()
		tt.Frame() // drain the previous layer's 60 Hz timer
		paints := motionPaints(tt, 100*time.Millisecond)
		if (paints > 0) != tc.motion || motionDue(tt) != tc.motion {
			t.Fatalf("offset %g, kind %s: %d paints, pending %v, want motion %v", y, layer.Kind, paints, motionDue(tt), tc.motion)
		}
	}
}

func BenchmarkThemePaint(b *testing.B) {
	for _, name := range []string{"petals", "clipped", "opaque-pane", "translucent-pane"} {
		b.Run(name, func(b *testing.B) {
			layers := []theme.Effect{{Kind: theme.Petals, Count: 64, Size: 4, Duration: 6, Opacity: 0.5, Color: theme.Color{OK: true, V: s.RGB(169, 149, 121)}}}
			var el ui.Element
			tt := ui.NewTester(func() {
				el = ui.Box().Style(s.Size(s.Fill))
				switch name {
				case "opaque-pane", "translucent-pane":
					fill := s.RGB(35, 45, 65)
					if name == "translucent-pane" {
						fill = fill.Alpha(.7)
					}
					Pane(ui.Current(), el, fill, true, 8)
				default:
					el.Draw(func(pt *ui.Painter, r ui.Rect) {
						if name == "clipped" {
							r.Y += r.H + 10
						}
						paintEffects(pt, r, layers)
					})
				}
			}, 192, 112)
			b.Cleanup(tt.Close)
			tt.Frame()
			b.ReportAllocs()
			for b.Loop() {
				el.Repaint() // measure the paint even for a static surface
				tt.Frame()
			}
		})
	}
}
