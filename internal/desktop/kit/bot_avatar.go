package kit

import (
	"hash/fnv"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// Bot avatars follow Runeglow's flat bot avatars (third_party_licenses/
// runeglow.md): a body outline with its depth showing under it and two
// dark pill eyes, drawn here by the Painter. A large one can move as
// Runeglow's idle avatar does: it bobs, blinks and glances about. Small
// ones keep still, and so does every one where the system asks for less
// motion.

// BotAvatarPrefix starts a bot avatar identifier: "bot-<shape>-<color>".
const BotAvatarPrefix = "bot-"

type botShape struct {
	Name, Body, Parts       string
	FaceX, FaceY, FaceScale float32
}

type botColor struct {
	Name string
	Hex  string
}

// botColors are the bodies' colors, Runeglow's types' own.
var botColors = []botColor{
	{"blue", "#35B8FF"}, {"violet", "#9A62FF"}, {"magenta", "#DC48FF"}, {"pink", "#EE8BDB"},
	{"red", "#EB7575"}, {"coral", "#FF8E72"}, {"apricot", "#EAA06F"}, {"yellow", "#EFDB8E"},
	{"lime", "#9CD66A"}, {"green", "#2FCB7A"}, {"teal", "#1ED3C6"}, {"silver", "#D5DBEA"},
}

// BotAvatarShapes are the shapes' names, in the picker's order.
func BotAvatarShapes() []string {
	out := make([]string, len(botShapes))
	for i, s := range botShapes {
		out[i] = s.Name
	}
	return out
}

// BotAvatarColors are the colors' names, in the picker's order.
func BotAvatarColors() []string {
	out := make([]string, len(botColors))
	for i, c := range botColors {
		out[i] = c.Name
	}
	return out
}

// BotAvatarID is the identifier of a shape in a color.
func BotAvatarID(shape, color string) string { return BotAvatarPrefix + shape + "-" + color }

// ParseBotAvatar is the shape and color a bot avatar identifier names,
// false for any other value or a shape or color this build has not.
func ParseBotAvatar(avatar string) (shape, color string, ok bool) {
	rest, found := strings.CutPrefix(avatar, BotAvatarPrefix)
	if !found {
		return "", "", false
	}
	shape, color, found = strings.Cut(rest, "-")
	if !found || botShapeIndex(shape) < 0 || botColorIndex(color) < 0 {
		return "", "", false
	}
	return shape, color, true
}

// BotAvatarFor is the bot avatar a seed picks, for a Bot without one or
// with an avatar of another kind: the same seed, the same picture.
func BotAvatarFor(seed string) string {
	h := botHash(seed)
	return BotAvatarID(botShapes[h%uint32(len(botShapes))].Name, botColors[(h/97)%uint32(len(botColors))].Name)
}

// botAvatarOf resolves any avatar value to a shape and a color.
func botAvatarOf(avatar string) (*botShape, botColor) {
	shape, color, ok := ParseBotAvatar(avatar)
	if !ok {
		shape, color, _ = ParseBotAvatar(BotAvatarFor(avatar))
	}
	return &botShapes[botShapeIndex(shape)], botColors[botColorIndex(color)]
}

func botShapeIndex(name string) int {
	for i, s := range botShapes {
		if s.Name == name {
			return i
		}
	}
	return -1
}

func botColorIndex(name string) int {
	for i, c := range botColors {
		if c.Name == name {
			return i
		}
	}
	return -1
}

func botHash(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

// BotMotion is how a bot avatar moves.
type BotMotion uint8

const (
	// BotStill draws the resting pose.
	BotStill BotMotion = iota
	// BotIdle bobs, blinks and glances about.
	BotIdle
)

// botAvatarMoves is the smallest avatar that moves: below it the motion
// is too small to read and only distracts.
const botAvatarMoves = 32

// BotAvatar draws a bot avatar identifier at a size, still. Any other
// value draws the avatar it seeds (BotAvatarFor).
func BotAvatar(c *ui.Context, avatar string, size float32) ui.Element {
	return BotAvatarMoving(c, avatar, size, BotStill)
}

// BotAvatarMoving is BotAvatar in motion; it keeps still below 32 DIP and
// where the system asks for less motion.
func BotAvatarMoving(c *ui.Context, avatar string, size float32, motion BotMotion) ui.Element {
	shape, color := botAvatarOf(avatar)
	if size < botAvatarMoves {
		motion = BotStill
	}
	seed := botHash(avatar)
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		pose := botRest
		if motion != BotStill && !p.Preferences().ReduceMotion {
			t := float64(p.Now().UnixNano()) / float64(time.Second)
			pose = botPoseAt(t, seed)
			p.AnimationFrameRate(30)
		}
		drawBot(p, r, shape, color, pose)
	})
}

// botPose is where a bot is in its motion, in body units: how far it has
// risen, where its eyes look and how open they are.
type botPose struct {
	Y, LookX, LookY, Open float32
}

var botRest = botPose{Open: 1}

// botPoseAt is a bot's pose at t seconds, for the seed that sets its
// phase and choices so that bots side by side do not move together.
func botPoseAt(t float64, seed uint32) botPose {
	phase := float64(seed%1000) / 1000
	pose := botRest
	const bob, glance = 3.4, 2.8
	const rise, reach, lift = 1.4, 3.6, 1.2
	pose.Y = -rise * float32(math.Sin(2*math.Pi*(t/bob+phase)))

	// Glances: each slot eases from the last slot's aim to its own.
	at := t/glance + phase*7
	slot := math.Floor(at)
	aim := func(n float64) (float32, float32) {
		h := botMix(seed, 'g', int64(n))
		if h%10 < 3 {
			return 0, 0 // a rest between glances
		}
		x := (float32(h%1000)/500 - 1) * reach
		y := (float32((h/1000)%1000)/500 - 1) * lift
		return x, y
	}
	x0, y0 := aim(slot - 1)
	x1, y1 := aim(slot)
	k := smooth(float32(math.Min(1, (at-slot)*glance/0.35)))
	pose.LookX = x0 + (x1-x0)*k
	pose.LookY = y0 + (y1-y0)*k

	// Blinks: one in every slot, at a moment the slot picks; now and then
	// a second one just after.
	const every, shut = 3.6, 0.17
	bt := t/every + phase*3
	bslot := math.Floor(bt)
	h := botMix(seed, 'b', int64(bslot))
	when := float64(h%1000) / 1000 * (every - 0.8)
	in := (bt - bslot) * every
	blink := func(start float64) float32 {
		u := (in - start) / shut
		if u < 0 || u > 1 {
			return 0
		}
		return float32(1 - math.Abs(2*u-1))
	}
	closed := blink(when)
	if h%4 == 0 {
		closed = max(closed, blink(when+0.28))
	}
	pose.Open = 1 - closed
	return pose
}

// botMix is a well-spread number for a seed, a kind of choice and a slot.
func botMix(seed uint32, kind byte, slot int64) uint32 {
	x := uint64(seed)<<32 ^ uint64(slot)*0x9e3779b97f4a7c15 ^ uint64(kind)<<56
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	x *= 0xc4ceb9fe1a85ec53
	x ^= x >> 33
	return uint32(x)
}

func smooth(k float32) float32 { return k * k * (3 - 2*k) }

// The flat look's numbers, in body units: the depth under the body, the
// eyes' spacing, height on the face and width (Runeglow's draw.ts).
const (
	botDepth  = 4
	botEyeGap = 25
	botEyeY   = 1
	botEyeW   = 12.6
)

var botInk = ui.Hex("#1E1A33")

// botPaths holds each outline parsed once.
var botPaths sync.Map // string → *ui.Path

func botPath(d string) *ui.Path {
	if d == "" {
		return nil
	}
	if p, ok := botPaths.Load(d); ok {
		return p.(*ui.Path)
	}
	p, _ := ui.ParsePath(d)
	botPaths.Store(d, p)
	return p
}

// drawBot paints a bot in r: the 100-unit box with its depth fits r, the
// body over its darker depth, the thin parts behind, the eyes on top.
func drawBot(p *ui.Painter, r ui.Rect, s *botShape, color botColor, pose botPose) {
	base := ui.Hex(color.Hex)
	depth := botShade(base, -0.2)
	k := min(r.W, r.H) / (100 + botDepth + 4)
	ox := r.X + (r.W-100*k)/2
	oy := r.Y + (r.H-(100+botDepth)*k)/2 + pose.Y*k
	body, parts := botPath(s.Body), botPath(s.Parts)
	place := ui.Scaling(k, k).Then(ui.Translation(ox, oy))
	p.Transform(place, 0, 0, func() {
		under := ui.Translation(0, botDepth)
		if parts != nil {
			p.Transform(under, 0, 0, func() { p.FillPath(parts, depth) })
			p.FillPath(parts, botShade(base, -0.06))
		}
		p.Transform(under, 0, 0, func() { p.FillPath(body, depth) })
		p.FillPath(body, base)
		face := ui.Scaling(s.FaceScale, s.FaceScale).Then(ui.Translation(s.FaceX, s.FaceY))
		p.Transform(face, 0, 0, func() {
			for _, side := range []float32{-1, 1} {
				drawBotEye(p, side*botEyeGap/2+pose.LookX*pose.Open, botEyeY+pose.LookY, pose)
			}
		})
	})
}

// drawBotEye strokes one eye centred at (x, y): an upright pill while
// open that squashes into a short line as it shuts, one curve morphing
// between the two as Runeglow's does.
func drawBotEye(p *ui.Painter, x, y float32, pose botPose) {
	e := max(0, min(1, pose.Open))
	x0 := 0.01*e + 5.4*(1-e)
	y0 := 1.1*e + 0.6*(1-e)
	cy := -3.3*e + 0.6*(1-e)
	w := botEyeW*e + 2.8*(1-e)
	eye := (&ui.Path{}).MoveTo(x-x0, y+y0).QuadTo(x, y+cy, x+x0, y+y0)
	p.StrokePath(eye, w, botInk)
}

// botShade moves a color's lightness by dl (−1…1), adding a little
// saturation as it darkens, as Runeglow's shade does.
func botShade(c ui.Color, dl float32) ui.Color {
	h, s, l := rgbToHSL(c)
	if dl < 0 {
		s += -dl * 0.25
	}
	return hslToRGB(h, min(1, s), max(0, min(1, l+dl)), c.A)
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
