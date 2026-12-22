package conversation

import (
	"encoding/csv"
	"encoding/json"
	"slices"
	"strings"

	"github.com/buger/jsonparser"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Layout metrics.
const (
	detailMax = 480 // mono details
)

// textSize is the size of the transcript's content text in DIPs: the
// message text size setting (kit.MessageTextSize, 14 unless set), which the
// message bodies take too. Every text of a turn derives from it and keeps
// what it was apart from 14: a mono detail is a DIP smaller, counts and
// captions two. Controls (buttons, menus, dialogs, tooltips) keep Kit's
// sizes.
func textSize(c *ui.Context) float32 { return kit.MessageTextSize(c) }

// A row's metrics for text of size, the reference's at 14: 24 DIPs high,
// its icon 16 and its caret 12.
func rowHeight(size float32) float32 { return size + 10 }
func rowIcon(size float32) float32   { return size + 2 }
func caretSize(size float32) float32 { return size - 2 }

// outputMax is five lines of a call's output, 20 DIPs each at 14.
func outputMax(size float32) float32 { return 100 * size / 14 }

// railMargin puts the rail's 1 DIP line under the icon's middle, and
// railPad starts the body where the label does, past the icon and the
// row's gap of 8: 7.5 and 15.5 at 14.
func railMargin(size float32) float32 { return rowIcon(size)/2 - 0.5 }
func railPad(size float32) float32    { return rowIcon(size)/2 + 7.5 }

// opened reports whether a disclosure is open. They start closed, and the
// state keeps the open ones alone, so the rows a long transcript scrolls
// through leave nothing behind.
func (s *State) opened(key string) bool { return s.open[key] }

// toggleFor opens a closed disclosure and closes an open one for session.
func (s *State) toggleFor(session, key string) {
	if s.open[key] {
		s.setOpen(session, key, false)
		if s.revealOpen == key {
			s.revealOpen = ""
			s.revealWaiting = false
		}
	} else {
		s.setOpen(session, key, true)
		s.revealOpen = key
		s.revealWaiting = false
	}
}

// flagged gives denied, interrupted and unexecuted calls, and background
// execution faults the warning color. Ordinary tool errors and command exits
// use the plain row.
func flagged(call Call) bool {
	return call.Warning || backgroundFailed(call.Background)
}

// backgroundFailed reports a fault, timeout, interruption or uncertain
// outcome of a background command. An exit code records a process result.
func backgroundFailed(b *Background) bool {
	if b == nil || b.Running || b.Exit != nil {
		return false
	}
	switch b.Outcome {
	case OutcomeFailed, OutcomeTimedOut, OutcomeInterrupted, OutcomeUnknown:
		return true
	}
	return false
}

// level puts a row's text of size level with its icon (kit.Level): centred
// in the row, or on the first line of a row that wraps.
func level(c *ui.Context, e ui.Element, size float32, wrap bool, label string) ui.Element {
	if wrap {
		return kit.LevelTop(c, e, size, rowHeight(size), label)
	}
	return kit.Level(c, e, size, label)
}

// levelSpan is level for a single-line ui.RichText of span in a row whose
// text is of size (kit.LevelSpan): what a sweep crosses, and a row's
// detail.
func levelSpan(c *ui.Context, e ui.Element, span ui.Span, size float32, wrap bool) ui.Element {
	if wrap {
		return kit.LevelSpanTop(c, e, span, size, rowHeight(size))
	}
	return kit.LevelSpan(c, e, span, size)
}

// disclosure is a row whose body shows below it on a rail while open.
// Opening is instant, as the reference's (Kit Collapsible without a
// motion_id).
// head builds the row's content; texts it gives the row's sweep shimmer
// as one band across the row.
func (s *State) disclosure(c *ui.Context, key string, head func(hovered, open bool, sw *kit.Sweep), top, bottom float32, body func()) {
	s.wrapping(c, key, false, head, top, bottom, func(ui.Element) { body() })
}

// railGap is between the rows on a rail.
const railGap = 8

func (s *State) tools(c *ui.Context, calls []Call, shimmer bool) {
	if !shimmer && slices.ContainsFunc(calls, func(call Call) bool { return call.Running || call.AwaitingModel }) {
		calls = slices.Clone(calls)
		for index := range calls {
			calls[index].Running, calls[index].AwaitingModel = false, false
		}
	}
	if s.CompactDisplay {
		s.conciseTools(c, calls)
		return
	}
	s.detailedTools(c, calls)
}

// kindGroup is a tool's row of several calls: its latest call counting the
// others (toolKindHead), opening to every call's own row.
func (s *State) kindGroup(c *ui.Context, key string, read func() []*Call) {
	s.wrapping(c, key, false, func(hovered, open bool, sw *kit.Sweep) {
		if run := read(); len(run) > 1 {
			summary(c, toolKindHead(run), hovered, true, open, sw)
		}
	}, 8, 8, func(rail ui.Element) { s.rows(c, rail, func() [][]*Call { return individualCalls(read()) }) })
}

// toolKindRuns gathers calls by tool, whatever their inputs, in the order
// each tool first ran: a growing turn adds to its rows rather than adding
// rows. A terminal call (a question, a plan review) keeps a row of its own.
func toolKindRuns(calls []Call) [][]*Call {
	// Unlike segments, these groups can interleave. Borrow only pointers for
	// the current frame; don't copy each call and its output into a new slice.
	type kindKey struct{ name, icon, label, labelKey string }
	at := make(map[kindKey]int)
	var runs [][]*Call
	for i := range calls {
		call := &calls[i]
		if call.Terminal {
			runs = append(runs, []*Call{call})
			continue
		}
		key := kindKey{call.Name, call.Icon, call.Label, call.LabelKey}
		j, ok := at[key]
		if !ok {
			j = len(runs)
			at[key] = j
			runs = append(runs, nil)
		}
		runs[j] = append(runs[j], call)
	}
	return runs
}

func skillTool(name string) bool {
	return name == "load_skill" || name == "read_skill_resource"
}

// Older disclosures can contain formatted arguments or results. Change only
// the top-level skill field in the displayed text, leaving paths, content,
// the original output and the copy action untouched.
func skillResultText(text string) string {
	if !strings.HasPrefix(strings.TrimSpace(text), "{") || !strings.Contains(text, `"skill"`) {
		return text
	}
	data := []byte(text)
	if !json.Valid(data) {
		return text
	}
	key, err := jsonparser.GetString(data, "skill")
	if err != nil {
		return text
	}
	name := protocol.SkillDisplayName(key)
	if name == key {
		return text
	}
	value, _ := json.Marshal(name)
	display, err := jsonparser.Set(data, value, "skill")
	if err != nil {
		return text
	}
	return string(display)
}

// toolKindHead is a tool's row: its latest call, active while any call runs,
// with its color following the latest call, and counting its distinct inputs
// so a file read four times counts once.
func toolKindHead(run []*Call) Call {
	head := *run[len(run)-1]
	head.wrap = false
	head.Output, head.Load, head.BackgroundDetail = nil, nil, nil
	inputs := map[string]bool{}
	for _, call := range run {
		inputs[call.Detail] = true
		head.Running = head.Running || call.Running
		head.AwaitingModel = head.AwaitingModel || call.AwaitingModel
	}
	head.count = len(inputs)
	return head
}

// The transcript is a conversation's only scroll: a group lays its rows out
// as the transcript's own content and an output shows a preview that opens
// in place, so the wheel never stops in a nested viewport and an opened row
// grows its group rather than leaving a fixed viewport partly empty.
const (
	shownRows     = 8   // a group's latest rows shown before Show earlier
	earlierPage   = 50  // the rows each Show earlier adds above them
	previewLines  = 12  // a closed output's lines, diff rows or table rows
	expandedLines = 400 // expanded text or diff lines
)

func normalizeCallOutput(call Call) Call {
	if call.Name == "generate_image" && !call.EarlyPreview && call.Output != nil && len(call.Output.Images) > 0 {
		// Generated pictures belong in the answer and output inventory. Keep the
		// original references for reply embeds without repeating the preview here.
		output := *call.Output
		output.Images = nil
		call.Output = &output
	}
	return call
}

// bare reports an output with nothing to display below its row.
func bare(call Call) bool {
	o := call.Output
	if o.Table != nil || o.Diff != nil || o.Text != "" || o.Copy != nil || len(o.Images) > 0 || len(o.Publications) > 0 || len(o.Notices) > 0 {
		return false
	}
	return o.Failure == ""
}

// output builds a call's result. A path list uses the file links in place
// of the aggregate preview, while retaining other parts of the result.
func (s *State) output(c *ui.Context, o *Output, paths bool) {
	s.renderOutput(c, Call{Output: o}, paths)
}

func (s *State) cancelCopy() {
	if s.copyCancel != nil {
		s.copyCancel()
		s.copyCancel = nil
	}
}

func (s *State) copyText(c *ui.Context, text string) {
	s.cancelCopy()
	c.WriteClipboard(text)
}

// copyOf is what a call's copy button copies.
func copyOf(o *Output) string {
	var parts []string
	for _, s := range []string{o.Failure, o.Text} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if o.Diff != nil {
		for _, l := range o.Diff.Lines {
			parts = append(parts, string(o.Diff.Op(l))+l.Text)
		}
	}
	if o.Table != nil {
		var tableText strings.Builder
		writer := csv.NewWriter(&tableText)
		writer.Comma = '\t'
		_ = writer.Write(o.Table.Columns)
		_ = writer.WriteAll(o.Table.Rows)
		parts = append(parts, strings.TrimSuffix(tableText.String(), "\n"))
	}
	return strings.Join(parts, "\n")
}

// Op returns a diff line's marker.
func (*Diff) Op(l DiffLine) byte {
	if l.Op == 0 {
		return ' '
	}
	return l.Op
}

// Steps are a task's progress rows: its state's icon and the step, settled
// ones struck through, the step in progress shimmering while active. The
// composer's task capsule shows them, in Kit's 14; the transcript shows
// them in its text size (stepRows).
func Steps(c *ui.Context, steps []Step, active bool) {
	ui.Dynamic(func() { stepRows(c, steps, active, 14, false, false) })
}

// QuietSteps are Steps for a summary that lists a whole plan at a glance
// (the session overview): a step to a line of 32 DIPs, cut short with its
// whole text as the tooltip, the settled ones muted but not struck through.
func QuietSteps(c *ui.Context, steps []Step, active, stopped bool) {
	stepRows(c, steps, active, 14, true, stopped)
}

func childCounts(kids []Child) (done, total int) {
	for _, k := range kids {
		if k.Status == ChildContinued {
			continue
		}
		total++
		if k.Status.Finished() {
			done++
		}
	}
	return done, total
}
