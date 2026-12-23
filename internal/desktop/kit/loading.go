package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// BusySize is the busy mark's size, and the most a mark beside 14 DIP text
// in a control is: the size of the icons there.
const BusySize = 14

// Loader is the app's loader, size across, in the muted color: a bright cell
// chasing its trail around a square. It is named as running work; Label
// renames it.
func Loader(c *ui.Context, size float32) ui.Element {
	return swirlMark(c, size, nil).Label(func() string { return i18n.T(c, "activity_running") })
}

// LoaderIn is Loader in color, the color of the row's text it marks.
func LoaderIn(c *ui.Context, size float32, color style.Color) ui.Element {
	return swirl(c, size, color).Label(func() string { return i18n.T(c, "activity_running") })
}

// Busy is the mark of the operation a control started, in the icon's place
// or before the label, BusySize across in the muted color: an arc turning
// in a faint circle, as Ring's loading arc. The control it is in is busy
// and names the operation.
func Busy(c *ui.Context) ui.Element {
	return BusySized(c, BusySize)
}

// BusySized is Busy size across: the mark of a step in progress in a list
// whose icons are that size.
func BusySized(c *ui.Context, size float32) ui.Element {
	return ringMark(c, size, nil)
}

// BusyIn is Busy in color, the color of the label it stands before on a
// filled button.
func BusyIn(c *ui.Context, color style.Color) ui.Element {
	return busyRing(c, BusySize, color)
}

// MyGo's loading plugin requests every display refresh for active marks.
// Keep loading.dev's shapes and timings on the same cadence as the other
// activity marks (see marks.go), including when a control resizes them.
func loaderMark(c *ui.Context, size float32, color *style.Color, duration time.Duration, paint func(*ui.Painter, ui.Rect, *ui.Path, float64, bool, style.Color)) ui.Element {
	if size <= 0 {
		size = loading.DefaultSize
	}
	var ink style.Color
	el := mark(c, size, duration, func(p *ui.Painter, r ui.Rect, path *ui.Path, cycles float64, still bool) {
		side := min(r.W, r.H)
		square := ui.Rect{X: r.X + (r.W-side)/2, Y: r.Y + (r.H-side)/2, W: side, H: side}
		paint(p, square, path, cycles-math.Floor(cycles), still, ink)
	}).Style(style.ClipInset(style.Inset{}))
	// Keep the animation clock and path when the palette changes. A nil
	// override uses muted ink; an explicit zero retains the text fallback.
	if color != nil && *color != (style.Color{}) {
		ink = *color
	} else {
		ui.Watch(func() style.Color {
			if color == nil {
				return theme.Of(c).MutedForeground
			}
			return c.Theme().Text
		}, func(next, _ style.Color) {
			ink = next
			el.Repaint()
		})
	}
	return el
}

// swirl lights the perimeter of a three-by-three grid clockwise. Draw
// in eighths of a DIP to preserve the gaps on low-density displays.
func swirl(c *ui.Context, size float32, color style.Color) ui.Element {
	return swirlMark(c, size, &color)
}

func swirlMark(c *ui.Context, size float32, color *style.Color) ui.Element {
	return loaderMark(c, size, color, 1200*time.Millisecond, func(p *ui.Painter, r ui.Rect, _ *ui.Path, phase float64, still bool, ink style.Color) {
		unit := r.W / 32
		for i, index := range [...]int{0, 1, 2, 5, 8, 7, 6, 3} {
			x, y := r.X+float32(2+11*(index%3))*unit, r.Y+float32(2+11*(index/3))*unit
			alpha := float32(0.6)
			if !still {
				age := phase + 1 - float64(i)/8
				alpha = float32(1 - 0.8*(age-math.Floor(age)))
			}
			p.Transform(ui.Scaling(0.125, 0.125).Then(ui.Translation(x, y)), func() {
				p.Fill(ui.Rect{W: 48 * unit, H: 48 * unit}, ink.Alpha(alpha), 16*unit)
			})
		}
	})
}

// busyRing rotates a fixed arc so its mask can be reused between frames.
func busyRing(c *ui.Context, size float32, color style.Color) ui.Element {
	return ringMark(c, size, &color)
}

func ringMark(c *ui.Context, size float32, color *style.Color) ui.Element {
	return loaderMark(c, size, color, 800*time.Millisecond, func(p *ui.Painter, r ui.Rect, path *ui.Path, phase float64, _ bool, ink style.Color) {
		x, y, k := r.X+r.W/2, r.Y+r.H/2, r.W/markBox
		p.Transform(ui.Scaling(k/8, k/8).Then(ui.Translation(r.X+0.75*k, r.Y+0.75*k)), func() {
			p.Border(ui.Rect{W: 180, H: 180}, ink.Alpha(0.2), 20, 90)
		})
		path.Reset().Circle(x, y, 20*k).Trim(0, float32(1.6/(2*math.Pi)))
		p.Transform(ui.Scaling(0.5, 0.5).Then(ui.Rotation(float32(360*phase))).Around(x, y), func() {
			p.StrokePath(path, 2*markStroke*k, ink)
		})
	})
}

func waitingTrace(c *ui.Context, size float32, color style.Color) ui.Element {
	return waitingMark(c, size, &color)
}

func waitingMark(c *ui.Context, size float32, color *style.Color) ui.Element {
	return loaderMark(c, size, color, 1200*time.Millisecond, func(p *ui.Painter, r ui.Rect, path *ui.Path, phase float64, _ bool, ink style.Color) {
		// The dash runs along the centerline, starting after the top left curve.
		k := r.W / 20
		p.Transform(ui.Scaling(k/8, k/8).Then(ui.Translation(r.X, r.Y)), func() {
			p.Border(ui.Rect{W: 160, H: 160}, ink.Alpha(0.2), 20, 42)
		})
		l, t := r.X+1.25*k, r.Y+1.25*k
		right, bottom := l+17.5*k, t+17.5*k
		radius := 4 * k
		d := radius * (1 - 0.55228475)
		path.Reset().MoveTo(l+radius, t).LineTo(right-radius, t).CubeTo(right-d, t, right, t+d, right, t+radius).
			LineTo(right, bottom-radius).CubeTo(right, bottom-d, right-d, bottom, right-radius, bottom).
			LineTo(l+radius, bottom).CubeTo(l+d, bottom, l, bottom-d, l, bottom-radius).
			LineTo(l, t+radius).CubeTo(l, t+d, l+d, t, l+radius, t).Close()
		length := (4*9.5 + 8*math.Pi) * k
		path.Dash((1-float32(phase))*length, 16*k, length-16*k)
		p.StrokePath(path, markStroke*k, ink)
	})
}
