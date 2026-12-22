package conversation

import (
	"slices"
	"strings"

	st "github.com/egoist/mygo/style"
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
	s.boundTools(c, func() []Call { return *run.calls.Get() }, shimmer)
}

// A single raw tool block can contain many independently clickable rows.
// The row identity is its first call, including as the last group grows.
// Use the position too because a replay can contain duplicate call IDs.
func (s *State) boundTools(c *ui.Context, read func() []Call, shimmer bool) {
	scope := s.contentScope()
	compact := s.CompactDisplay
	type key struct {
		index int
		first string
	}
	runs := ui.NewMemoFunc(func() [][]Call {
		calls := read()
		if !shimmer {
			calls = slices.Clone(calls)
			for i := range calls {
				calls[i].Running, calls[i].AwaitingModel = false, false
			}
		}
		if compact {
			return conciseSegments(calls)
		}
		return detailedSegments(calls)
	}, nil)
	order := ui.NewMemoFunc(func() []key {
		rows := runs.Get()
		keys := make([]key, len(rows))
		for i, row := range rows {
			keys[i] = key{i, row[0].ID}
		}
		return keys
	}, slices.Equal[[]key])
	ui.Column().Style(st.Gap(railGap)).Children(func() {
		ui.For(order.Get, func(k key) key { return k }, func(k key) {
			calls := ui.NewMemoFunc(func() []Call {
				rows := runs.Get()
				if k.index >= len(rows) || rows[k.index][0].ID != k.first {
					return nil
				}
				return rows[k.index]
			}, func(a, b []Call) bool {
				return matchesBlocks([]Block{{Kind: ToolsBlock, Calls: a}}, []Block{{Kind: ToolsBlock, Calls: b}})
			})
			grouped := ui.NewMemo(func() bool { return len(calls.Get()) > 1 && !compact })
			ui.Column().Key("link-" + k.first).Style(st.Shrink(0)).Children(func() {
				if k.index > 0 {
					ui.Dynamic(func() { connector(c) })
				}
				ui.Dynamic(func() {
					scope(func() {
						if grouped.Get() {
							s.wrapping(c, "tool-run-"+k.first, false, func(hovered, open bool, sw *kit.Sweep) {
								if run := calls.Get(); len(run) > 1 {
									summary(c, conciseSummary(c, run), hovered, true, open, sw)
								}
							}, 8, 8, func(rail ui.Element) {
								if run := calls.Get(); len(run) > 1 {
									s.toolRunBody(c, rail, run)
								}
							})
							return
						}
						if run := calls.Get(); len(run) > 0 {
							if compact {
								s.conciseToolRow(c, run)
							} else {
								s.row(c, run[0])
							}
						}
					})
				})
			})
		})
	})
}
