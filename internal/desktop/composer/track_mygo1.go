//go:build mygo1

package composer

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// track is the effort slider on MyGo's SliderBase (keys, dragging, the slider
// role) with a 26 DIP rounded track, white ticks and a 32 DIP thumb.
// The highest level uses a danger-to-warning gradient with a moving sheen.
// MyGo's StepSlider does not support gradient fills or dots.
func track(c *ui.Context, value *float64, steps int, highest bool) ui.Element {
	p := theme.Of(c)
	hi := float64(steps - 1)
	level := ui.NewSignal(*value)
	s := ui.SliderBase(level, 0, hi, ui.SliderOptions{Step: 1}).Label(i18n.T(c, "composer_effort")).
		Style(style.Width(style.Fill), style.Height(40), style.Padding(0, 16+8, 0, 16+8), style.NoShrink(true))
	s.OnChange(func() { *value = level.Peek(); highest = *value == hi; s.Repaint() })
	s.Draw(func(pt *ui.Painter, r ui.Rect) {
		surface := p.Floating()
		frac := float32(min(max(*value/hi, 0), 1))
		base := ui.Rect{X: r.X + 8, Y: r.Y + 7, W: r.W - 16, H: 26}
		inner := ui.Rect{X: base.X + 16, W: base.W - 32}
		tx := inner.X + inner.W*frac
		trackFill := surface.Mix(p.Slider, 0.48)
		pt.Fill(base, trackFill, 13)
		if frac > 0 {
			pt.Clip(base, 13, func() {
				// The fill ends under the thumb's center at every width, so the
				// opaque thumb always covers its end; clipped to the base, it is
				// round on the left and square on the right.
				fill := ui.Rect{X: base.X, Y: base.Y, W: tx - base.X, H: base.H}
				if highest {
					pt.FillGradient(fill, ui.LinearGradient{From: p.Danger, To: p.Warning, Angle: 90}, 0)
					if !pt.Preferences().ReduceMotion {
						pt.AnimationFrameRate(kit.FPS)
						phase := float32(pt.Now().UnixMilli()%1600) / 1600
						x := fill.X - fill.W*0.4 + fill.W*1.4*phase
						// The sheen is white light over the gradient in both modes.
						sheen := p.DangerForeground
						pt.Clip(fill, 0, func() {
							pt.FillGradient(ui.Rect{X: x, Y: fill.Y, W: fill.W * 0.4, H: fill.H}, ui.LinearGradient{
								Angle: 90, Stops: []ui.GradientStop{{Color: sheen.Alpha(0)}, {Color: sheen.Alpha(0.28), At: 0.5}, {Color: sheen.Alpha(0), At: 1}},
							}, 0)
						})
					}
				} else {
					pt.Fill(fill, p.Primary, 0)
				}
			})
		}
		for i := range steps {
			x := inner.X + inner.W*float32(i)/float32(hi)
			pt.Fill(ui.Rect{X: x - 2, Y: base.Y + 11, W: 4, H: 4}, theme.OnTint, 2)
		}
		thumb := p.SliderThumb
		if p.Dark {
			thumb = p.Foreground
		}
		t := ui.Rect{X: tx - 16, Y: base.Y + 13 - 16, W: 32, H: 32}
		pt.Shadow(t, 16, 0, 1, 2, 0, p.Backdrop().Alpha(0.12))
		// Opaque, so the fill and dots under it never show through.
		pt.Fill(t, kit.Opaque(thumb), 16)
		pt.Border(t, p.Border, 1, 16)
	})
	return s
}
