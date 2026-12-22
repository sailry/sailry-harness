package conversation

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// The tool summary at the end of a live reply grows independently of the
// preceding selectable paragraphs. Several raw blocks may form one run.
type liveToolRun struct {
	first   string
	start   int
	calls   *ui.Signal[*[]Call]
	running *ui.Signal[bool]
}

func toolTail(blocks []Block) (int, []Call) {
	start := len(blocks)
	for start > 0 && blocks[start-1].Kind == ToolsBlock {
		start--
	}
	if start == len(blocks) {
		return start, nil
	}
	calls := blocks[start].Calls
	if start+1 < len(blocks) {
		calls = slices.Clone(calls)
		for _, b := range blocks[start+1:] {
			calls = append(calls, b.Calls...)
		}
	}
	for _, call := range calls {
		if call.Terminal {
			return start, nil
		}
	}
	return start, calls
}

func runningCalls(calls []Call) bool {
	return slices.ContainsFunc(calls, func(c Call) bool { return c.Running })
}

// A change to a file binding must still invalidate a paragraph with an embed.
func plainToolPrefix(blocks []Block) bool {
	for _, b := range blocks {
		if b.Kind != TextBlock && b.Kind != ReasoningBlock || strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://") || strings.Contains(b.Text, "```") || strings.Contains(b.Text, "~~~") {
			return false
		}
	}
	return true
}

func (v *mountedStream) bindTools(calls []Call) {
	if v.tools != nil || v.shape.generation == 0 || v.shape.phase != ExecutingTool || len(calls) == 0 || calls[0].ID == "" {
		return
	}
	start, tail := toolTail(v.prefix)
	if len(calls) != len(tail) || tail[0].ID != calls[0].ID {
		return
	}
	snapshot := slices.Clone(calls)
	v.tools = &liveToolRun{first: calls[0].ID, start: start, calls: ui.NewSignal(&snapshot), running: ui.NewSignal(runningCalls(calls))}
}

func (v *mountedStream) refreshTools(prior, next streamShape, blocks []Block) bool {
	run := v.tools
	if run == nil || next.phase != ExecutingTool || next.generation == 0 {
		return false
	}
	start, calls := toolTail(blocks)
	if start != run.start || len(calls) == 0 || calls[0].ID != run.first {
		return false
	}
	prior.blocks = next.blocks
	if prior.resource != next.resource && len(v.input.images)+len(v.input.files)+len(v.citations) == 0 && plainToolPrefix(blocks[:start]) {
		prior.resource = next.resource
	}
	if prior != next {
		return false
	}
	// Compare a private copy before publishing, including in-place edits.
	if v.shape.resource == next.resource && v.matchesPrefix(blocks) {
		return true
	}
	candidate := &mountedStream{shape: next, text: v.text}
	if !candidate.capturePrefix(blocks) {
		return false
	}
	before := *v
	before.prefix = v.prefix[:start]
	if !before.matchesPrefix(blocks[:start]) {
		return false
	}
	v.prefix = candidate.prefix
	run.calls.Set(&calls)
	run.running.Set(runningCalls(calls))
	return true
}

// The clickable summary owns its press, focus and expansion. Only the label
// and the expanded detail list subscribe to the latest calls.
func (s *State) liveTools(c *ui.Context, run *liveToolRun, shimmer bool) {
	s.boundTools(c, run.first, func() []Call { return *run.calls.Get() }, shimmer)
}

func (s *State) boundTools(c *ui.Context, first string, read func() []Call, shimmer bool) {
	scope := s.contentScope()
	singleGroup := func() bool {
		calls := read()
		return !s.CompactDisplay && shimmer && len(calls) > 1 && len(detailedSegments(calls)) == 1
	}
	// Show builds outside a binding. Track the summary's own font preference
	// in Dynamic, with a memo separating it from the changing call counts.
	grouped := ui.NewMemo(singleGroup)
	ui.Dynamic(func() {
		scope(func() {
			if !grouped.Get() {
				s.tools(c, read(), shimmer)
				return
			}
			s.wrapping(c, "tool-run-"+first, false, func(hovered, open bool, sw *kit.Sweep) {
				summary(c, conciseSummary(c, read()), hovered, true, open, sw)
			}, 8, 8, func(rail ui.Element) { s.toolRunBody(c, rail, read()) })
		})
	})
}
