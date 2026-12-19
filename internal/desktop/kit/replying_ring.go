//go:build !mygo1

package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Live reply and running marks share one spectrum: a pastel glass ribbon in
// a dark theme and its deeper kin in a light one, where pastels fade into
// the page.
var (
	spectrumDark   = []string{"#7dd3fc", "#a5b4fc", "#f0abfc", "#fda4af", "#fde68a", "#86efac"}
	spectrumLight  = []string{"#0ea5e9", "#6366f1", "#d946ef", "#f43f5e", "#f59e0b", "#22c55e"}
	darkRingStops  = ringStops(spectrumDark)
	lightRingStops = ringStops(spectrumLight)
)

func spectrumStops(dark bool) []ui.GradientStop {
	if dark {
		return darkRingStops
	}
	return lightRingStops
}

func ringStops(hexes []string) []ui.GradientStop {
	stops := make([]ui.GradientStop, 0, len(hexes)+1)
	for i, h := range hexes {
		stops = append(stops, ui.GradientStop{Color: ui.Hex(h), At: float32(i) / float32(len(hexes))})
	}
	return append(stops, ui.GradientStop{Color: ui.Hex(hexes[0]), At: 1})
}

// SpectrumRing is a ring of diameter d, its stroke width, turning once per
// period. glint lays a still highlight at its top left, so the colors seem
// to flow under glass.
func SpectrumRing(c *ui.Context, key string, d, width float32, period time.Duration, glint bool) ui.Element {
	ring := ui.Box(c.Key(key)).Size(d, d).Shrink(0).PassThrough()
	// A view-level loop would rebuild the transcript and sidebar on every tick.
	fps := ActivityFrameRate(c)
	stops := spectrumStops(theme.Of(c).Dark)
	period = max(period, time.Millisecond)
	type motion struct {
		start  time.Time
		bounds ui.Rect
		width  float32
		path   ui.Path
	}
	now := c.Now()
	state := ui.Local(ring, "turn", func() motion { return motion{start: now} })
	ring.Draw(func(p *ui.Painter, r ui.Rect) {
		if visible := visibleMotionRect(p, r); visible.W <= 0 || visible.H <= 0 {
			return
		}
		if r != state.bounds || width != state.width {
			state.path.Reset().Circle(r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-width)/2)
			state.bounds, state.width = r, width
		}
		var angle float32
		if fps > 0 {
			angle = float32(p.Now().Sub(state.start)%period) / float32(period) * 360
			p.AnimationFrameRate(fps)
		}
		p.StrokePathConicGradient(&state.path, width, ui.ConicGradient{Stops: stops, Angle: angle})
	})
	if glint {
		ui.Box(c.Key(key+"-glint")).Absolute().Top(0).Left(0).Size(d, d).Radius(d/2).Border(width, ui.Color{}).PassThrough().
			BorderLinearGradient(ui.LinearGradient{Angle: 160, Stops: []ui.GradientStop{{Color: white.Alpha(0.8), At: 0}, {Color: white.Alpha(0), At: 0.4}}})
	}
	return ring
}

// ReplyingRing circles an avatar of diameter while its speaker replies: 2 DIPs
// out from its edge, outside its box, so nothing around it moves. When child is
// non-nil, ReplyingRing wraps child inside a centered diameter×diameter box;
// when child is nil, it draws only the absolute ring overlay inside an already
// sized parent container.
func ReplyingRing(c *ui.Context, diameter float32, child func()) {
	draw := func() {
		const gap, width = 2, 1.5
		inset := float32(-(gap + width))
		outer := diameter - 2*inset
		ui.Box(c.Key("replying")).Absolute().Top(inset).Left(inset).Size(outer, outer).PassThrough().Children(func() {
			SpectrumRing(c, "ring", outer, width, 4*time.Second, true)
		})
	}
	if child == nil {
		draw()
		return
	}
	ui.Row(c).Size(diameter, diameter).Shrink(0).Center().Children(func() {
		child()
		draw()
	})
}

// ScrollFadeMask fades el's leading and trailing edges over edge (0..0.5) along
// angle (90 horizontal, 180 vertical) whenever content extends past them.
func ScrollFadeMask(el ui.Element, pos, maxPos, angle, edge float32) {
	if maxPos <= 0.5 {
		return
	}
	// ui.Color channels are uint8 (0..255); A: 255 is fully opaque in an alpha mask.
	shown := ui.Color{A: 255}
	start, end := shown, shown
	if pos > 0.5 {
		start = ui.Color{}
	}
	if pos < maxPos-0.5 {
		end = ui.Color{}
	}
	el.MaskLinearGradient(ui.LinearGradient{Angle: angle, Stops: []ui.GradientStop{
		{Color: start, At: 0},
		{Color: shown, At: edge},
		{Color: shown, At: 1 - edge},
		{Color: end, At: 1},
	}})
}
