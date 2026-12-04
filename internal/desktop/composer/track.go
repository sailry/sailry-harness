package composer

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// track is the effort slider on MyGo's SliderBase (keys, dragging, the slider
// role), drawn as the reference draws it, a 26 DIP rounded base at 16% of the
// slider color, the fill to the thumb in the emphasis color, or a danger-to-
// warning gradient with a moving sheen at the highest level, a dot per level
// and a 32 DIP thumb. Custom drawing: MyGo's StepSlider has neither the
// gradient fill nor the dots. The track is only shown for two or more levels.
func track(c *ui.Context, value *float64, steps int, highest bool) ui.Element {
	p := theme.Of(c)
	hi := float64(steps - 1)
	s := ui.SliderBase(c.Key("effort"), value, 0, hi).Step(1).Label(i18n.T(c, "composer_effort")).
		FillWidth().Height(40).PaddingX(16 + 8).Shrink(0)
	s.Draw(func(pt *ui.Painter, r ui.Rect) {
		surface := p.Floating()
		frac := float32(min(max(*value/hi, 0), 1))
		base := ui.Rect{X: r.X + 8, Y: r.Y + 7, W: r.W - 16, H: 26}
		inner := ui.Rect{X: base.X + 16, W: base.W - 32}
		tx := inner.X + inner.W*frac
		trackFill := surface.Mix(p.Slider, 0.16)
		if p.Dark {
			trackFill = ui.RGBA(0, 0, 0, 0.42)
		}
		pt.Fill(base, trackFill, 13)
		if p.Dark {
			pt.Stroke(base, ui.RGBA(255, 255, 255, 0.08), 13, 1)
		}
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
		dot := p.SliderThumb
		if p.Dark {
			dot = p.MutedForeground
		}
		for i := range steps {
			x := inner.X + inner.W*float32(i)/float32(hi)
			pt.Fill(ui.Rect{X: x - 2, Y: base.Y + 11, W: 4, H: 4}, dot, 2)
		}
		thumb := p.SliderThumb
		if p.Dark {
			thumb = p.Foreground
		}
		t := ui.Rect{X: tx - 16, Y: base.Y + 13 - 16, W: 32, H: 32}
		pt.Shadow(t, 16, 0, 1, 2, 0, p.Backdrop().Alpha(0.12))
		// Opaque, so the fill and dots under it never show through.
		pt.Fill(t, kit.Opaque(thumb), 16)
		pt.Stroke(t, p.Border, 16, 1)
	})
	return s
}
