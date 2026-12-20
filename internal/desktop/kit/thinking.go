package kit

import (
	"time"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Thinking is the thinking indicator's state: what the run does picks its
// mark.
type Thinking int

const (
	// Breathing is the thinking mark held still: no known phase.
	Breathing Thinking = iota
	// Working: tools or subagents run (the loader's mark).
	Working
	// Searching: the model thinks or the request waits.
	Searching
	// Composing: the model writes the answer.
	Composing
	// Waiting: the run is queued behind another.
	Waiting
)

// ThinkingOf maps a phase's label key to its state (ui/thinking state).
func ThinkingOf(phase string) Thinking {
	switch phase {
	case "turn_awaiting_response", "turn_thinking":
		return Searching
	case "turn_generating":
		return Composing
	case "turn_tools_running", "turn_waiting_children", "turn_waiting_child":
		return Working
	case "turn_queued":
		return Waiting
	}
	return Breathing
}

// Indicator draws the phase's mark next to its label. Active marks
// share the paint-only schedule. With no phase, show a stationary dot.
func Indicator(c *ui.Context, st Thinking, size float32) ui.Element {
	if st == Working {
		return swirlMark(c, size, nil)
	}
	switch st {
	case Searching:
		return Loop(c, size, theme.Of(c).MutedForeground)
	case Composing:
		return Chevrons(c, size, theme.Of(c).MutedForeground)
	case Waiting:
		return waitingTrace(c, size, theme.Of(c).MutedForeground)
	}
	// A stationary mark has no animation clock or pause state to watch.
	if size <= 0 {
		size = loading.DefaultSize
	}
	dot := ui.Box().Style(style.Size(size), style.Shrink(0)).Role(ui.RoleProgress)
	var ink style.Color
	ui.Watch(func() style.Color { return theme.Of(c).MutedForeground }, func(next, _ style.Color) {
		ink = next
		dot.Repaint()
	})
	start := c.Now()
	var phase float32
	return dot.Draw(func(p *ui.Painter, r ui.Rect) {
		if !start.IsZero() {
			const cycle = 1200 * time.Millisecond
			phase = ui.CubicBezier(0, 0, .58, 1)(float32(p.Now().Sub(start)%cycle) / float32(cycle))
			start = time.Time{}
		}
		// Match the first frame of loading.Pulse and its reduced-motion halo.
		// Use the plugin's 16-unit view box at 8x precision so the dot
		// lands on the same subpixel boundaries at fractional scale.
		scale := min(r.W, r.H) / 128
		fill := func(d, opacity float32) {
			t := ui.Matrix{A: scale, D: scale, X: r.X + (r.W-d*scale)/2, Y: r.Y + (r.H-d*scale)/2}
			p.Transform(t, func() { p.Fill(ui.Rect{W: d, H: d}, ink.Alpha(opacity), d/2) })
		}
		if p.ReduceMotion() {
			fill(128, .2)
		} else {
			fill(32+96*phase, .4*(1-phase))
		}
		fill(32, 1)
	})
}
