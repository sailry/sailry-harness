package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// The border beam follows Runeglow's border beam ('md', colorful;
// third_party_licenses/runeglow.md): colored lights fixed round a box's
// edge, a window that turns about the box and shows them with a white
// highlight at its head, and the same light inside the edge, softer. The
// hues drift a little either way. A box's beam fades in while its work
// runs and out when it stops.

// BorderBeamTurn is how long the beam takes to go round.
const BorderBeamTurn = 1960 * time.Millisecond

// BorderBeamFade is how long the beam takes to show and to go.
const BorderBeamFade = 600 * time.Millisecond

// BorderBeamFastTurn is the duration of a single-revolution action glow sweep.
const BorderBeamFastTurn = 750 * time.Millisecond

// beamLight is one of the colors round the edge: where it sits, in
// fractions of the box from its top left (outside 0..1 sits past the edge),
// and how wide it reaches in DIP.
type beamLight struct {
	color ui.Color
	x, y  float32
	reach float32
}

var beamLights = [...]beamLight{
	{ui.RGB(255, 50, 100), 0.33, -0.074, 70},
	{ui.RGB(40, 140, 255), 0.12, -0.05, 60},
	{ui.RGB(50, 200, 80), 0.021, 0.683, 70},
	{ui.RGB(30, 185, 170), 0.021, 0.683, 35},
	{ui.RGB(100, 70, 255), 0.744, 1, 180},
	{ui.RGB(40, 140, 255), 0.55, 1, 85},
	{ui.RGB(255, 120, 40), 0.939, 0, 74},
	{ui.RGB(240, 50, 180), 1, 0.271, 42},
	{ui.RGB(180, 40, 240), 1, 0.271, 52},
}

var (
	beamWindowAt = [8]float32{0.30, 0.36, 0.44, 0.52, 0.80, 0.86, 0.92, 0.95}
	beamWindowV  = [8]float32{0, 0.1, 0.35, 1, 1, 0.35, 0.1, 0}
	beamHeadAt   = [9]float32{0.54, 0.57, 0.60, 0.63, 0.66, 0.69, 0.72, 0.75, 0.78}
	beamHeadV    = [9]float32{0, 0.1, 0.3, 0.6, 0.75, 0.6, 0.3, 0.1, 0}
)

// beamWindow is how much of the lights the turning window shows at u, the
// fraction of a turn from its start (Runeglow's mask).
func beamWindow(u float32) float32 {
	return ramp(u, beamWindowAt[:], beamWindowV[:])
}

// beamHead is the white highlight at the window's head.
func beamHead(u float32) float32 {
	return ramp(u, beamHeadAt[:], beamHeadV[:])
}

// ramp is the piecewise linear value through (at[i], v[i]), 0 outside.
func ramp(u float32, at, v []float32) float32 {
	if u <= at[0] || u >= at[len(at)-1] {
		return 0
	}
	for i := 1; i < len(at); i++ {
		if u <= at[i] {
			k := (u - at[i-1]) / (at[i] - at[i-1])
			return v[i-1] + (v[i]-v[i-1])*k
		}
	}
	return 0
}

// BorderBeamLevel eases a box's beam toward shown while running, on el,
// and is how much of it shows now.
func BorderBeamLevel(el ui.Element, running bool) float32 {
	target := float32(0)
	if running {
		target = 1
	}
	return el.Animate("border-beam", target, BorderBeamFade)
}

// BorderBeam draws the beam over r's rounded edge, of radius, at level
// (0 hidden, 1 shown), lit for a dark or a light page. It asks for the
// next frame while it shows, and keeps still where the system asks for
// less motion.
func BorderBeam(pt *ui.Painter, r ui.Rect, radius, level float32, dark bool) {
	BorderBeamAtRate(pt, r, radius, level, dark, 30)
}

// BorderBeamAtRate uses the activity rate captured during view construction.
func BorderBeamAtRate(pt *ui.Painter, r ui.Rect, radius, level float32, dark bool, fps float32) {
	if level <= 0 || r.W <= 1.5 || r.H <= 1.5 {
		return
	}
	if visible := visibleMotionRect(pt, r); visible.W <= 0 || visible.H <= 0 {
		return
	}
	var turn, hue float32
	if fps > 0 && !pt.Preferences().ReduceMotion {
		t := float64(pt.Now().UnixNano()) / float64(time.Second)
		turn = float32(math.Mod(t/BorderBeamTurn.Seconds(), 1))
		hue = 30 * float32(math.Sin(2*math.Pi*t/12))
		pt.AnimationFrameRate(fps)
	}
	drawBeam(pt, r, radius, level, dark, turn, hue)
}

// BorderBeamSweep draws a single-revolution (one-shot) border beam sweep
// starting at startedAt and ending cleanly after BorderBeamFastTurn.
func BorderBeamSweep(pt *ui.Painter, r ui.Rect, radius float32, startedAt time.Time, dark bool) {
	if startedAt.IsZero() || r.W <= 1.5 || r.H <= 1.5 {
		return
	}
	elapsed := pt.Now().Sub(startedAt)
	if elapsed < 0 || elapsed >= BorderBeamFastTurn {
		return
	}
	progress := float32(elapsed.Seconds() / BorderBeamFastTurn.Seconds())
	var level float32
	switch {
	case progress < 0.15:
		level = progress / 0.15
	case progress > 0.78:
		level = (1 - progress) / 0.22
	default:
		level = 1
	}
	if level <= 0 {
		return
	}
	turn := progress
	var hue float32
	if pt.Preferences().ReduceMotion {
		turn = 0
		pt.After(BorderBeamFastTurn - elapsed)
	} else {
		hue = 30 * float32(math.Sin(2*math.Pi*float64(progress)))
		pt.AnimationFrameRate(FPS)
	}
	drawBeam(pt, r, radius, level, dark, turn, hue)
}

var beamGlowRings = [6]struct{ width, alpha float32 }{
	{24, 0.035}, {19, 0.045}, {14, 0.06}, {10, 0.08}, {6, 0.11}, {3, 0.16},
}

// drawBeam is BorderBeam at a turn (0..1) and a hue shift in degrees.
func drawBeam(pt *ui.Painter, r ui.Rect, radius, level float32, dark bool, turn, hue float32) {
	tmpl := buildBeamTemplate(r, turn, hue, dark)
	edge := beamEdge(r, radius)
	var stops [beamSteps + 3]ui.GradientStop
	// The light inside the edge: strokes centered on it, clipped to the box.
	pt.Clip(r, radius, func() {
		for _, ring := range beamGlowRings {
			pt.StrokePathConicGradient(edge, ring.width, tmpl.gradient(stops[:], level*ring.alpha))
		}
	})
	pt.StrokePathConicGradient(edge, 1.5, tmpl.gradient(stops[:], level*0.85))
}

// beamEdge is r's rounded outline, centered on its edge, for a stroke.
func beamEdge(r ui.Rect, radius float32) *ui.Path {
	x, y, w, h := r.X+0.75, r.Y+0.75, r.W-1.5, r.H-1.5
	rad := max(0, min(radius-0.75, w/2, h/2))
	k := rad * 0.4477
	return new(ui.Path).MoveTo(x+rad, y).LineTo(x+w-rad, y).CubeTo(x+w-k, y, x+w, y+k, x+w, y+rad).
		LineTo(x+w, y+h-rad).CubeTo(x+w, y+h-k, x+w-k, y+h, x+w-rad, y+h).
		LineTo(x+rad, y+h).CubeTo(x+k, y+h, x, y+h-k, x, y+h-rad).
		LineTo(x, y+rad).CubeTo(x, y+k, x+k, y, x+rad, y).Close()
}

// beamSteps is how finely the gradient follows the lights across the
// window: MyGo takes 32 stops at most, three of them the window's
// transparent ends.
const beamSteps = 28

type beamStopTemplate struct {
	col   ui.Color
	alpha float32
	at    float32
}

type beamTemplate struct {
	angle float32
	stops [beamSteps + 3]beamStopTemplate
}

func buildBeamTemplate(r ui.Rect, turn, hue float32, dark bool) beamTemplate {
	cx, cy := r.W/2, r.H/2
	var dirs [len(beamLights)]struct {
		angle, invTwoVar float32
		col              ui.Color
	}
	for i, l := range beamLights {
		dx, dy := l.x*r.W-cx, l.y*r.H-cy
		// Clockwise from upwards, as the gradient's angles are.
		a := float32(math.Atan2(float64(dx), float64(-dy))) * 180 / math.Pi
		dist := max(1, float32(math.Hypot(float64(dx), float64(dy))))
		reach := max(4, l.reach/dist*180/math.Pi/2)
		dirs[i] = struct {
			angle, invTwoVar float32
			col              ui.Color
		}{angle: a, invTwoVar: 1 / (2 * reach * reach), col: beamHue(l.color, hue)}
	}
	head := ui.RGB(255, 255, 255)
	headAlpha := float32(1)
	if !dark {
		head, headAlpha = ui.RGB(0, 0, 0), 0.7
	}
	const from, to = 0.30, 0.95
	tmpl := beamTemplate{angle: turn * 360}
	tmpl.stops[0] = beamStopTemplate{col: ui.Transparent, alpha: 0, at: 0}
	for i := 0; i <= beamSteps; i++ {
		u := from + (to-from)*float32(i)/beamSteps
		angle := (turn + u) * 360
		var sr, sg, sb, sum float32
		for j := range dirs {
			d := float32(math.Abs(math.Remainder(float64(angle-dirs[j].angle), 360)))
			wgt := float32(math.Exp(-float64(d * d * dirs[j].invTwoVar)))
			sr += float32(dirs[j].col.R) * wgt
			sg += float32(dirs[j].col.G) * wgt
			sb += float32(dirs[j].col.B) * wgt
			sum += wgt
		}
		col := head
		if sum > 0 {
			col = ui.RGB(uint8(sr/sum), uint8(sg/sum), uint8(sb/sum))
		}
		lit := min(1, sum) * beamWindow(u)
		w := beamHead(u) * headAlpha
		col = col.Mix(head, w/max(w+lit, 0.001))
		tmpl.stops[i+1] = beamStopTemplate{col: col, alpha: min(1, lit+w), at: u}
	}
	tmpl.stops[beamSteps+2] = beamStopTemplate{col: ui.Transparent, alpha: 0, at: 1}
	return tmpl
}

func (tmpl *beamTemplate) gradient(stops []ui.GradientStop, alpha float32) ui.ConicGradient {
	for i, s := range tmpl.stops {
		// Every stop takes its alpha, zero included: a stop where the window
		// closes keeps its hue but must not show, or the gradient paints
		// the closed part of the turn solid.
		stops[i] = ui.GradientStop{Color: s.col.Alpha(s.alpha * alpha), At: s.at}
	}
	return ui.ConicGradient{Stops: stops, Angle: tmpl.angle}
}

// beamGradient is the beam's colors round r's center at a turn. The
// gradient turns with the window, so its stops cover the window alone;
// each takes the lights near where its direction meets the edge, shown as
// far as the window shows it, with the head's highlight over them.
func beamGradient(r ui.Rect, turn, hue float32, dark bool, alpha float32) ui.ConicGradient {
	tmpl := buildBeamTemplate(r, turn, hue, dark)
	stops := make([]ui.GradientStop, beamSteps+3)
	return tmpl.gradient(stops, alpha)
}

// beamHue turns a color's hue by deg.
func beamHue(c ui.Color, deg float32) ui.Color {
	if deg == 0 {
		return c
	}
	h, s, l := rgbToHSL(c)
	return hslToRGB(h+deg/360, s, l, c.A)
}

func rgbToHSL(c ui.Color) (h, s, l float32) {
	r, g, b := float32(c.R)/255, float32(c.G)/255, float32(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func hslToRGB(h, s, l float32, a uint8) ui.Color {
	if s == 0 {
		v := uint8(l*255 + 0.5)
		return ui.Color{R: v, G: v, B: v, A: a}
	}
	q := l + s - l*s
	if l < 0.5 {
		q = l * (1 + s)
	}
	pp := 2*l - q
	f := func(t float32) uint8 {
		t -= float32(math.Floor(float64(t)))
		var v float32
		switch {
		case t < 1.0/6:
			v = pp + (q-pp)*6*t
		case t < 0.5:
			v = q
		case t < 2.0/3:
			v = pp + (q-pp)*(2.0/3-t)*6
		default:
			v = pp
		}
		return uint8(v*255 + 0.5)
	}
	return ui.Color{R: f(h + 1.0/3), G: f(h), B: f(h - 1.0/3), A: a}
}
