//go:build mygo1

package kit

import (
	"github.com/egoist/mygo/plugins/loading"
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
	color := theme.Of(c).MutedForeground
	switch st {
	case Working:
		return swirl(c, size, color)
	case Searching:
		return Loop(c, size, color)
	case Composing:
		return Chevrons(c, size, color)
	case Waiting:
		return waitingTrace(c, size, color)
	}
	return loading.Pulse(loading.Options{Paused: func() bool { return true }, Size: size, Color: color})
}
