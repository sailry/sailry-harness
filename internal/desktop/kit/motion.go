// Package kit holds Sailry's shared components: the look of the reference
// app's Kit, built on MyGo's widgets, with every color and size from
// internal/desktop/theme. Pages compose them and add only their layout.
package kit

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// FPS caps decorative effects and one-shot transitions.
const FPS = 60

const sweepPeriod = 1500 * time.Millisecond

// ActivityFrameRate keeps looping indicators on a shared cadence. MyGo
// repaints the window at the fastest requested rate. Keep progress visible
// in unfocused windows without throttling user input or one-shot transitions.
// Read this in a binding or effect, not in a retained paint callback.
func ActivityFrameRate(c *ui.Context) float32 {
	if c.Preferences().ReduceMotion || c.WindowHidden().Get() {
		return 0
	}
	if !c.WindowActive().Get() {
		return 10
	}
	return 30
}

// RequestActivityFrame aligns periodic indicators to the same clock even
// when mounted at different times or waking after a pause. Relative frame
// intervals would let each phase trigger its own window paint. MyGo owns
// each element's timer and stops renewing it when the element leaves view.
func RequestActivityFrame(p *ui.Painter, r ui.Rect, fps float32) bool {
	if fps <= 0 {
		return false
	}
	if v := visibleMotionRect(p, r); v.W <= 0 || v.H <= 0 {
		return false
	}
	activityWake(p, fps, 0)
	return true
}

// Round the next wake up to a frame boundary. Compute from the start of
// each second so that 30 and 10 Hz share ticks without accumulating drift.
func activityWake(p *ui.Painter, fps float32, after time.Duration) {
	// A deferred wake that lands exactly on a tick can use that tick.
	delay := max(0, after-time.Nanosecond)
	ns := int64(p.Now().Add(delay).Nanosecond())
	hz := max(1, int64(fps))
	const second = int64(time.Second)
	tick := ns*hz/second + 1
	next := (tick*second + hz - 1) / hz
	p.RepaintAfter(delay + time.Duration(next-ns))
}

// BindActivityRate follows focus and motion preferences without rebuilding the
// view. The drawing reads only its mounted state, never the context.
func BindActivityRate(c *ui.Context, el ui.Element) func() float32 {
	var fps float32
	ui.Watch(func() float32 { return ActivityFrameRate(c) }, func(rate, _ float32) {
		fps = rate
		el.Repaint()
	})
	return func() float32 { return fps }
}

func visibleMotionRect(p *ui.Painter, r ui.Rect) ui.Rect {
	v := p.Visible()
	x, y := max(r.X, v.X), max(r.Y, v.Y)
	return ui.Rect{X: x, Y: y, W: min(r.X+r.W, v.X+v.W) - x, H: min(r.Y+r.H, v.Y+v.H) - y}
}

// Fast is Kit's motion duration for small transitions (the jump button's
// fade, popovers): 200 ms.
const Fast = 200 * time.Millisecond

// EaseOutCubic is Kit's ease_out_cubic: 1 - (1-t)^3.
func EaseOutCubic(t float32) float32 {
	u := 1 - t
	return 1 - u*u*u
}

// Shimmer is a label with a highlight sweeping across it every 1.5 s, as Kit's
// ShimmerText marks the running activity. It is a Sweep of its own; the
// texts of one row share one with Sweep.Text.
func Shimmer(c *ui.Context, text string, size float32, color style.Color) ui.Element {
	var sw Sweep
	span := ui.Span{Text: text, Style: style.Of(style.FontSize(size), style.TextColor(color))}
	return sw.Text(c, ui.Spans([]ui.Span{span}).Style(style.SingleLine(true)), span)
}

// Sweep is one shimmer band across a row (Kit's ShimmerText): 12 clipped
// layers form a soft highlight 0.6 of the row wide, crossing it every 1.5 s.
// Smoothstep opacity eases the edges into the unchanged base text color.
// Every text given to Text shows the part of the band over it, each in its
// own font and color, so the band moves across them as one; what is not
// given (an icon) has none. The band is placed in the row's box, which Frame records as the
// row paints: paint only, nothing is rebuilt. Custom drawing: MyGo has no
// text highlight that moves. It draws at the activity rate and stays still with Reduce
// Motion.
type Sweep struct {
	row    ui.Rect
	labels int
}

// Each retained label owns its span. Shape only when its width, base font or
// direction changes, never once per layer or animation frame.
type sweepLabel struct {
	width, x float32
	layout   *ui.TextLayout
}

func (l *sweepLabel) fit(span ui.Span, font style.Attr, rtl bool, width float32) {
	width = max(width, 1)
	if l.width == width {
		return
	}
	*l = sweepLabel{width: width}
	layout := ui.ShapeRichTextWith([]ui.Span{span}, font, ui.TextShape{RTL: rtl, Width: width})
	if len(layout.Lines) <= 1 {
		l.layout = layout
		return
	}
	// SingleLine reserves a theme-sized ellipsis, then keeps whole graphemes
	// from the first paragraph. MyGo's layout and cluster offsets count runes.
	markWidth := ui.ShapeText("…", font, 0).Width
	if markWidth > width {
		return
	}
	paragraph, _, _ := strings.Cut(span.Text, "\n")
	span.Text = strings.TrimSuffix(paragraph, "\r")
	full := ui.ShapeRichText([]ui.Span{span}, font, 0)
	advances := make([]float32, len(full.Runes))
	for _, line := range full.Lines {
		for _, glyph := range line.Glyphs {
			advances[glyph.Cluster] += glyph.Advance
		}
	}
	var used float32
	cut := 0
	for cut < len(advances) {
		next := full.NextBoundary(cut)
		var step float32
		for _, a := range advances[cut:next] {
			step += a
		}
		if used+step+markWidth > width {
			break
		}
		used += step
		cut = next
	}
	// A larger styled ellipsis or changed kerning may cost another grapheme.
	for {
		for cut > 0 && unicode.IsSpace(full.Runes[cut-1]) {
			cut--
		}
		if cut == 0 {
			span = ui.Span{Text: "…"}
		} else {
			span.Text = string(full.Runes[:cut]) + "…"
		}
		l.layout = ui.ShapeRichText([]ui.Span{span}, font, 0)
		if l.layout.Width <= width+1e-3 || cut == 0 {
			break
		}
		cut = full.PreviousBoundary(cut)
	}
	if rtl || layout.Lines[0].RTL {
		l.x = width - l.layout.Width
	}
}

// Frame makes row the box the band crosses. Call it on the row's element
// after its children are built; it does nothing when no text took the
// band. A single label uses its own width so the band stays visible even
// when the containing row spans a wide transcript.
func (s *Sweep) Frame(row ui.Element) {
	if s.labels > 1 {
		row.Draw(func(_ *ui.Painter, r ui.Rect) { s.row = r })
	}
}

// Text draws the band over e, a single-line span with constant attributes and
// the theme's font and size as its base style, so the text and band use
// the same baseline. Without a Frame, the band crosses e alone.
func (s *Sweep) Text(c *ui.Context, e ui.Element, span ui.Span) ui.Element {
	ink := style.Resolve(span.Style).TextColor()
	return s.TextBound(c, e, span, func() style.Color { return ink })
}

// TextBound keeps the same glyphs and band while their base ink changes.
// The element binds the same color to the underlying single-line text.
func (s *Sweep) TextBound(c *ui.Context, e ui.Element, span ui.Span, ink func() style.Color) ui.Element {
	if span.Text == "" {
		return e
	}
	s.labels++
	const layers = 12
	var colors [layers]style.Color
	var label sweepLabel
	var font style.Attr
	var rtl bool
	var fps float32
	ui.Effect(func() {
		fps = ActivityFrameRate(c)
		p := theme.Of(c)
		color := c.Theme().Resolve(ink())
		peak, hi := float32(0.75), p.Background.MixOklab(color, 0.2)
		if p.Dark {
			peak, hi = 0.6, p.Foreground.MixOklab(color, 0.2)
			if color == p.Foreground {
				hi = p.MutedForeground
			}
		}
		var previous float32
		for i := range layers {
			t := float32(i+1) / layers
			opacity := t * t * (3 - 2*t)
			colors[i] = hi.Alpha(peak * (opacity - previous))
			previous = opacity
		}
		font = style.Of(style.Font(c.Theme().Font), style.FontSize(c.Theme().FontSize))
		rtl = c.Direction() == ui.RightToLeft
		label = sweepLabel{}
		e.Repaint()
	})
	return e.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if fps == 0 {
			return
		}
		visible := visibleMotionRect(pt, r)
		if visible.W <= 0 || visible.H <= 0 {
			return
		}
		row := s.row
		if row.W <= 0 {
			row = r
		}
		spread := 0.6 * row.W
		origin, travel := row.X-spread, row.W+2*spread
		// The band moves linearly. Wake when its leading edge next enters
		// this visible text box, not at every refresh across the row's gaps.
		crossing := func(x float32) time.Duration {
			return time.Duration(float64((x-origin)/travel) * float64(sweepPeriod))
		}
		enter := max(0, crossing(visible.X-spread/2))
		leave := min(sweepPeriod, crossing(visible.X+visible.W+spread/2))
		if enter >= leave {
			return
		}
		now := pt.Now()
		elapsed := now.Sub(now.Truncate(sweepPeriod))
		if elapsed < enter {
			activityWake(pt, fps, enter-elapsed)
			return
		}
		if elapsed >= leave {
			activityWake(pt, fps, sweepPeriod-elapsed+enter)
			return
		}
		activityWake(pt, fps, 0)
		center := origin + float32(elapsed)/float32(sweepPeriod)*travel
		label.fit(span, font, rtl, r.W)
		if label.layout == nil {
			return
		}
		pt.Clip(r, 0, func() {
			for i := range layers {
				half := spread / 2 * (1 - float32(i)/layers)
				if center+half <= visible.X || center-half >= visible.X+visible.W {
					break // all remaining clips are narrower
				}
				pt.Clip(ui.Rect{X: center - half, Y: r.Y, W: 2 * half, H: r.H}, 0, func() {
					pt.Text(label.layout, r.X+label.x, r.Y, colors[i])
				})
			}
		})
	})
}

// Identicon is a subagent's mark: its agent mark in its color while it runs,
// turning, and muted once it settles.
func Identicon(c *ui.Context, id string, running bool, size float32) ui.Element {
	color := theme.Of(c).MutedForeground
	if running {
		color = AgentColor(c, id)
	}
	return Agent(c, id, color, running, size)
}

// AgentColor is the color an agent's ID picks.
func AgentColor(c *ui.Context, id string) style.Color {
	_, tint := identity(id)
	pair := theme.Identicon[tint]
	if theme.Of(c).Dark {
		return pair[0]
	}
	return pair[1]
}

// Agent is an agent's procedural mark: one of eight SVG designs its ID picks,
// drawn as an icon in color. Turning, it makes a 450 ms smoothstep revolution
// each second (identicon::rotation), at the activity frame rate, and rests under Reduce
// Motion. Custom drawing: MyGo's Avatar draws initials, not procedural marks,
// and custom drawing lets a resting mark sleep between turns.
func Agent(c *ui.Context, id string, color style.Color, turning bool, size float32) ui.Element {
	shape, _ := identity(id)
	svg := agentDesigns[shape]
	if !turning {
		return ui.Icon(svg).Style(style.FontSize(size), style.TextColor(color), style.Shrink(0))
	}
	box := ui.Box().Style(style.Size(size), style.Shrink(0))
	rate := BindActivityRate(c, box)
	return box.Draw(func(pt *ui.Painter, r ui.Rect) {
		if visible := visibleMotionRect(pt, r); visible.W <= 0 || visible.H <= 0 {
			return
		}
		fps := rate()
		if fps == 0 {
			pt.Icon(svg, r, color)
			return
		}
		const spin = 450 * time.Millisecond
		now := pt.Now()
		elapsed := now.Sub(now.Truncate(time.Second))
		if elapsed >= spin {
			pt.Icon(svg, r, color)
			activityWake(pt, fps, time.Second-elapsed)
			return
		}
		activityWake(pt, fps, 0)
		t := float32(elapsed) / float32(spin)
		turn := t * t * (3 - 2*t) * 360
		pt.Transform(ui.Rotation(turn).Around(r.X+r.W/2, r.Y+r.H/2), func() { pt.Icon(svg, r, color) })
	})
}

// identity is the design and color an ID picks: FNV-1a 64 of its bytes,
// modulo 8 and its bits from 16 modulo 8, the same on every platform.
func identity(id string) (shape, tint int) {
	h := fnv.New64a()
	h.Write([]byte(id))
	sum := h.Sum64()
	return int(sum % 8), int((sum >> 16) % 8)
}

// agentDesigns are a petal repeated around the center, then a center dot.
var agentDesigns = func() (out [8]*ui.SVG) {
	counts := [8]int{6, 4, 8, 8, 5, 6, 4, 10}
	petals := [8]string{
		"<ellipse cx='12' cy='6.8' rx='3.1' ry='4.5' opacity='.45'/><ellipse cx='12' cy='6.3' rx='1.5' ry='2.3' opacity='.5'/>",
		"<circle cx='12' cy='6.5' r='4.5' opacity='.45'/><circle cx='12' cy='5.6' r='2' opacity='.42'/>",
		"<rect x='10.6' y='1.5' width='2.8' height='7.2' rx='1.4' opacity='.7'/>",
		"<path d='M12 2 Q16 9 12 12 Q8 9 12 2' opacity='.42'/>",
		"<ellipse cx='12' cy='6.5' rx='3.7' ry='4.8' opacity='.5'/>",
		"<circle cx='12' cy='5.5' r='2.6' opacity='.6'/><circle cx='12' cy='9' r='1.4' opacity='.42'/>",
		"<path d='M12 2 L15 8 L12 12 L9 8 Z' opacity='.6'/><circle cx='12' cy='5' r='1.3' opacity='.45'/>",
		"<ellipse cx='12' cy='6.5' rx='1.4' ry='4.8' opacity='.5'/>",
	}
	for shape := range out {
		var b strings.Builder
		b.WriteString("<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='black'>")
		for i := range counts[shape] {
			fmt.Fprintf(&b, "<g transform='rotate(%g 12 12)'>%s</g>", float32(i)*360/float32(counts[shape]), petals[shape])
		}
		b.WriteString("<circle cx='12' cy='12' r='2.3' opacity='.85'/></svg>")
		out[shape] = ui.MustParseSVG([]byte(b.String()))
	}
	return out
}()
