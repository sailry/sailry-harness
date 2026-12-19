//go:build mygo1

// Tooltip and Placement are adapted from Lobe MyGo's overlay.Tooltip and
// overlay placement (github.com/lobehub/lobe-mygo pkg/overlay/tooltip.go
// and pkg/overlay/placement.go at 5b3ecde), with the motion presets they
// use (pkg/motion/transition.go Tooltip and Toward, pkg/motion/spring.go):
//
// MIT License
//
// Copyright (c) 2026 LobeHub
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: the tip through Floating at the palette's radius, MyGo's
// tooltip padding, width and font size, a muted shortcut text in place of
// display.Hotkey's key cap, and the motion inlined.

package kit

import (
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Placement is the side of its anchor a tip or hover card shows on. Where
// there is no room there, it shows on the opposite side, its motion
// mirrored.
type Placement int

const (
	Top Placement = iota
	Bottom
	Left
	Right
)

// TooltipProps set a Tooltip's side and an optional shortcut.
type TooltipProps struct {
	// Placement is the side of the anchor the tip shows on.
	Placement Placement
	// Hotkey shows the keys that do the same after the text, muted, as
	// KeyText writes them.
	Hotkey string
}

var tipContent = &ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.CubicBezier(.215, .61, .355, 1)}, Opacity: true}
var tipSpring = spring(.7, .003, 280*time.Millisecond)

func (p Placement) side() ui.Side {
	switch p {
	case Bottom:
		return ui.SideBottom
	case Left:
		return ui.SideLeft
	case Right:
		return ui.SideRight
	default:
		return ui.SideTop
	}
}

func toward(side ui.Side, scale, distance float32) s.Attr {
	x, y := float32(0), -distance
	switch side {
	case ui.SideTop:
		y = distance
	case ui.SideLeft:
		x, y = distance, 0
	case ui.SideRight:
		x, y = -distance, 0
	}
	return s.Of(s.Opacity(0), s.Scale(scale), s.Translate(x, y))
}

// TipMotion scales from the actual anchor edge, including after a flip.
func TipMotion(p Placement) s.Attr {
	pose := toward(p.side(), .97, 3)
	return s.Of(s.Enter(pose), s.Exit(pose), ui.Animate(&ui.Transition{
		Animation: tipSpring, ExitDuration: 100 * time.Millisecond, ExitEase: ui.CubicBezier(.4, 0, 1, 1),
		Flip: true, Pose: true, Opacity: true, Colors: true,
	}))
}

// Attach makes a free-standing hover card next to anchor.
func Attach(anchor ui.Element, p Placement, gap float32, content func(ui.Element)) {
	ui.AttachTo(anchor, ui.Placement{Side: p.side(), Align: s.Center, Offset: gap}, func(panel ui.Element) {
		content(panel.Style(TipMotion(p)))
	})
}

func tipBase(c *ui.Context, anchor ui.Element, text string, place Placement, fill func(ui.Element)) {
	if text == "" {
		return
	}
	anchor.TooltipPlacement(ui.Placement{Side: place.side(), Align: s.Center, Offset: 6})
	l := windowLayers[c]
	inside := l != nil && l.inside > 0
	ui.TooltipBase(anchor, text, func(tip ui.Element) {
		if !inside && TipsHidden(c) {
			tip.Hidden(true)
			return
		}
		Anchored(tip, anchor, TipLayer)
		Floating(c, tip).Style(TipMotion(place), s.Dynamic(func() s.Attr {
			t := c.Theme()
			return s.Of(s.Radius(theme.Of(c).Radius), s.MaxWidth(t.Space(80)), s.FontSize(t.FontSize))
		}))
		fill(tip)
	})
}

// Tooltip describes its anchor even while another layer hides the tip.
func Tooltip(c *ui.Context, anchor ui.Element, text string, props ...TooltipProps) {
	var o TooltipProps
	if len(props) > 0 {
		o = props[0]
	}
	tipBase(c, anchor, text, o.Placement, func(tip ui.Element) {
		tip.Style(s.Padding(5, 8))
		ui.Row().Style(s.Gap(6), s.Enter(s.Opacity(0)), ui.Animate(tipContent)).Children(func() {
			ui.Text(text)
			if o.Hotkey != "" {
				ui.Text(o.Hotkey).Style(s.SingleLine(true), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
			}
		})
	})
}

// spring is Lobe MyGo's motion.Spring: a spring of damping ratio zeta
// that settles within threshold of its target at settle.
func spring(zeta, threshold float64, settle time.Duration) ui.Animation {
	const step, horizon = 0.0005, 60.0
	last := 0.0
	for t := 0.0; t < horizon; t += step {
		if math.Abs(stepResponse(zeta, t)-1) > threshold {
			last = t
		}
	}
	omega := last / settle.Seconds()
	return ui.Animation{Spring: ui.SpringOptions{Stiffness: omega * omega, Damping: 2 * zeta * omega, Mass: 1}}
}

func stepResponse(zeta, t float64) float64 {
	if zeta >= 1 {
		return 1 - math.Exp(-t)*(1+t)
	}
	wd := math.Sqrt(1 - zeta*zeta)
	return 1 - math.Exp(-zeta*t)*(math.Cos(wd*t)+zeta/wd*math.Sin(wd*t))
}

// ChartTipRow is one figure of a ChartTip: a swatch in its series color
// (none while Swatch is zero), its label and its value.
type ChartTipRow struct {
	Label, Value string
	Swatch       s.Color
}

// ChartTip is what a chart mark shows on hover: a muted heading such as
// the date, an optional emphasized total, then its figures with labels and
// right-aligned values, and an optional footer row under a divider.
type ChartTip struct {
	Heading, Title string
	Rows           []ChartTipRow
	Footer         *ChartTipRow
}

// ChartTooltip shows tip by anchor as a Tooltip does, laid out as a small
// card rather than plain lines, so a chart's figures read as a table. The
// tip's text also describes anchor to assistive technology.
func ChartTooltip(c *ui.Context, anchor ui.Element, tip ChartTip) {
	lines := []string{tip.Heading}
	if tip.Title != "" {
		lines = append(lines, tip.Title)
	}
	for _, r := range tip.Rows {
		lines = append(lines, r.Label+" "+r.Value)
	}
	if r := tip.Footer; r != nil {
		lines = append(lines, r.Label+" "+r.Value)
	}
	tipBase(c, anchor, strings.Join(lines, "\n"), Top, func(panel ui.Element) {
		panel.Style(s.MinWidth(160), s.Padding(8, 10), s.Gap(6), s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).Foreground }))
		muted := s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })
		row := func(r ChartTipRow, strong bool) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				if r.Swatch != (s.Color{}) {
					ui.Box().Style(s.Size(8, 8), s.Radius(2), s.Shrink(0), s.Background(r.Swatch))
				}
				label := ui.Text(r.Label).Style(s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if !strong {
					label.Style(muted)
				}
				ui.Text(r.Value).Style(s.SingleLine(true), s.Shrink(0))
			})
		}
		ui.Text(tip.Heading).Style(s.SingleLine(true), muted)
		if tip.Title != "" {
			ui.Text(tip.Title).Style(s.SingleLine(true))
		}
		if len(tip.Rows) > 0 {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, r := range tip.Rows {
					row(r, false)
				}
			})
		}
		if tip.Footer != nil {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return theme.Of(c).Border }))
			row(*tip.Footer, true)
		}
	})
}
