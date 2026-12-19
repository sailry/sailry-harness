//go:build mygo1

package kit

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// RingSize is the progress ring's diameter.
const RingSize = 15

// Ring draws a progress ring 15 across in a tone's color: a track at 20% of
// it and, over it, the arc of percent (0 to 100) clockwise from the top, or
// while loading an arc that sweeps round once a second (a still quarter
// under Reduce Motion). It is a picture, not a control, named label. Custom
// drawing: pinned MyGo has a progress bar and a spinner of spokes, no
// progress circle.
func Ring(c *ui.Context, percent float64, loading bool, tone Tone, label string) ui.Element {
	return RingSized(c, RingSize, RingSize*0.15, percent, loading, tone, label)
}

type ringPaths struct {
	track, arc ui.Path
	cx, cy     float32
	rad        float32
	from, to   float64
	hasTrack   bool
	hasArc     bool
}

// RingSized is Ring at another diameter and stroke width: the context
// meter's gauge.
func RingSized(c *ui.Context, size, stroke float32, percent float64, loading bool, tone Tone, label string) ui.Element {
	box, _ := ringSized(c, size, stroke, func() float64 { return percent }, func() bool { return loading }, tone, label)
	return box
}

func ringSized(c *ui.Context, size, stroke float32, percent func() float64, loading func() bool, tone Tone, label string) (ui.Element, *ringPaths) {
	box := ui.Box().Style(style.Size(size), style.Shrink(0)).Label(label)
	p := &ringPaths{}
	var color style.Color
	var fps float32
	var value float64
	var busy bool
	ui.Effect(func() {
		color, fps = tone.color(theme.Of(c)), ActivityFrameRate(c)
		value, busy = percent(), loading()
		box.Repaint()
	})
	return box.Draw(func(pt *ui.Painter, r ui.Rect) {
		if visible := visibleMotionRect(pt, r); visible.W <= 0 || visible.H <= 0 {
			return
		}
		cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-stroke)/2
		if !p.hasTrack || p.cx != cx || p.cy != cy || p.rad != rad {
			p.track.Reset().Circle(cx, cy, rad)
			p.cx, p.cy, p.rad = cx, cy, rad
			p.hasTrack = true
			p.hasArc = false
		}
		pt.StrokePath(&p.track, stroke, color.Alpha(0.2))
		from, to := 0.0, min(max(value, 0), 100)/100
		if busy {
			// The end eases round in a second, the start follows through
			// its second half.
			from, to = 0, 0.25
			if fps > 0 {
				t := float64(pt.Now().UnixMilli()%1000) / 1000
				from, to = ringEase(min(max((t-0.5)/0.5, 0), 1)), ringEase(t)
				pt.AnimationFrameRate(fps)
			}
		}
		if to <= from {
			return
		}
		if !p.hasArc || p.from != from || p.to != to {
			p.arc.Reset()
			steps := max(2, int(math.Ceil(64*(to-from))))
			for i := 0; i <= steps; i++ {
				a := 2*math.Pi*(from+(to-from)*float64(i)/float64(steps)) - math.Pi/2
				x, y := cx+rad*float32(math.Cos(a)), cy+rad*float32(math.Sin(a))
				if i == 0 {
					p.arc.MoveTo(x, y)
				} else {
					p.arc.LineTo(x, y)
				}
			}
			p.from, p.to, p.hasArc = from, to, true
		}
		pt.StrokePath(&p.arc, stroke, color)
	}), p
}

// ringEase is the quadratic ease in and out of the loading sweep.
func ringEase(t float64) float64 {
	if t < 0.5 {
		return 2 * t * t
	}
	return 1 - 2*(1-t)*(1-t)
}
