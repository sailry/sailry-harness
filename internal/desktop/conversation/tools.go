package conversation

import (
	"cmp"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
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

// rowColor is the color of a row's icon and label, first match winning.
func rowColor(p *theme.Palette, call Call, hovered bool) ui.Color {
	switch {
	case call.Failed:
		return p.Danger
	case call.Pending || flagged(call):
		return p.Warning
	}
	return activityInk(p, hovered)
}

func activityInk(p *theme.Palette, hovered bool) ui.Color {
	if hovered {
		return p.HeadingInk()
	}
	return p.SecondaryInk()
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

// summary builds a row's content: status icon, label, input detail and caret.
// A running row, or one awaiting the model, shimmers its label and detail
// with one band across the row, sw's; the icon has none.
func summary(c *ui.Context, call Call, hovered, caret, open bool, sw *kit.Sweep) {
	p := theme.Of(c)
	size := textSize(c)
	color := rowColor(p, call, hovered)
	quiet := !call.Failed && !call.Pending && !flagged(call)

	icon := icons.ByName(call.Icon)
	if call.Pending {
		icon = icons.Help
	} else if icon == nil {
		icon = icons.Settings2
	}
	// The running mark and each icon are keyed apart and cross-fade
	// (glyphFade): the one going fades where it was as the next fades in,
	// so the slot is never empty as a row's calls start and settle.
	var ic ui.Element
	if call.Running && quiet {
		ic = runningMark(c, size).Transition(glyphFade)
	} else {
		ic = ui.Icon(c.Key(fmt.Sprintf("icon-%s-%t", call.Icon, call.Pending)), icon).FontSize(rowIcon(size)).Shrink(0).TextColor(color).Transition(glyphFade)
	}
	if call.wrap {
		ic.Margin((rowHeight(size)-rowIcon(size))/2, 0, 0, 0)
	}
	label := call.Label
	if label == "" && call.LabelKey != "" {
		label = i18n.T(c, call.LabelKey)
	}
	shimmer := call.Running && quiet || awaitingModel(call)
	switch {
	case label != "" && (shimmer || !call.wrap):
		// Laid out as the sweep draws it (kit.Sweep.Text), running or not,
		// so the label stays where it is when the row settles.
		span := ui.Span{Text: label, Size: size, Color: color}
		t := levelSpan(c, ui.RichText(c, span).SingleLine().Shrink(0), span, size, call.wrap)
		if shimmer {
			sw.Text(c, t, span)
		}
	case call.wrap:
		level(c, ui.Text(c, label).FontSize(size).Grow(1).Shrink(1).MinWidth(0).TextColor(color), size, true, label)
	}
	// A tool's count follows its label, which its calls share, so it stays
	// put as the detail after it changes length with each call.
	if call.count > 1 {
		countMark(c, size, call.count, color)
	}
	detail, code := call.Detail, call.Code
	if detail != "" {
		span := ui.Span{Text: detail, Size: size, Color: color}
		if code {
			span.Font, span.Size = "monospace", size
		}
		// Laid out as the sweep draws it, on the label's baseline.
		// A row's new detail, keyed by its text, comes up from a dim start
		// (detailEnter), under its sweep too; a steady one, a concise row's
		// sum, updates in place as it counts.
		fade := !call.steady
		dc := c.Key("detail")
		if fade {
			dc = c.Key("detail-" + detail)
		}
		d := ui.RichText(dc, span).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if fade {
			d.Transition(detailEnter)
		} else {
			d.Transition(rowGlide)
		}
		d = levelSpan(c, d, span, size, call.wrap)
		if code {
			d.MaxWidth(detailMax)
		}
		if shimmer {
			sw.Text(c, d, span)
		}
	}
	if call.count <= 1 && !call.Running && !call.AwaitingModel {
		metaMark(c, call, size, color)
	}
	if call.Failed {
		failedMark(c, size)
	}
	if caret {
		chevron := icons.ChevronRight
		if open {
			chevron = icons.ChevronDown
		}
		ch := ui.Icon(c, chevron).FontSize(caretSize(size)).Shrink(0).TextColor(color)
		if call.wrap {
			ch.Margin((rowHeight(size)-caretSize(size))/2, 0, 0, 0)
		}
	}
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

// rowSize gives a row the summary's height for text of size: 24 DIPs at
// 14, or, for a label that wraps, the full width, at least that tall, with
// the icon and caret where a row of one line has them, level with
// the first line (kit.LevelTop).
func rowSize(e ui.Element, size float32, wrap bool) ui.Element {
	if wrap {
		return e.FillWidth().MinHeight(rowHeight(size)).AlignItems(ui.Start)
	}
	return e.Height(rowHeight(size))
}

// plain is a row without details: no caret.
func plain(c *ui.Context, key any, call Call) {
	row := rowSize(ui.Row(c.Key(key)), textSize(c), call.wrap).Gap(8).MaxWidthPercent(100)
	if !call.wrap {
		row.AlignSelf(ui.Start)
	}
	hovered := row.Hovered()
	sw := &kit.Sweep{}
	row.Children(func() { summary(c, call, hovered, false, false, sw) })
	sw.Frame(row)
}

// pathRow is a file a call touched, as a plain row: it opens the file as a
// link of the content does (State.follow) when the application opens files.
func (s *State) pathRow(c *ui.Context, path string) {
	call := Call{Label: "", Icon: "file-text", Detail: path, Code: true}
	if s.OpenLink == nil {
		plain(c, path, call)
		return
	}
	session := s.renderSession
	row := rowSize(ui.ButtonBase(c.Key(path)).Label(path), textSize(c), false).Gap(8).AlignSelf(ui.Start).MaxWidthPercent(100).
		Justify(ui.Start).Cursor(ui.CursorPointer)
	hovered := row.Hovered() || row.FocusVisible()
	sw := &kit.Sweep{}
	row.Children(func() { summary(c, call, hovered, false, false, sw) }).OnClick(func() { s.follow(c, session, pathLink(path)) })
	sw.Frame(row)
}

// A published document may have no workspace path. Open the captured file
// through this transcript's actions rather than treating its name as a URL.
func (s *State) publicationLinks(c *ui.Context, files []File) {
	slot := s.renderSlot
	if slot == "" {
		slot = s.renderSession
	}
	list := s.lists[slot]
	if list == nil || list.frame.actions == nil {
		return
	}
	actions := list.frame.actions
	for _, file := range files {
		row := rowSize(ui.ButtonBase(c.Key(file.ID)).Label(file.Path), textSize(c), false).Gap(8).AlignSelf(ui.Start).MaxWidthPercent(100).Justify(ui.Start).Cursor(ui.CursorPointer)
		row.Children(func() {
			ui.Image(c, icons.FileTypeIcon(file.Path)).Size(16, 16).Fit(ui.Contain)
			ui.Text(c, file.Path).FontSize(textSize(c)).SingleLine().TextColor(theme.Of(c).Primary)
		}).OnClick(func() {
			if file.Kind == OtherFile && !file.Document {
				actions.FileAction(file, Reveal)
			} else {
				actions.OpenFile(file)
			}
		})
	}
}

// disclosure is a row whose body shows below it on a rail while open.
// Opening is instant, as the reference's (Kit Collapsible without a
// motion_id).
// head builds the row's content; texts it gives the row's sweep shimmer
// as one band across the row.
func (s *State) disclosure(c *ui.Context, key string, head func(hovered, open bool, sw *kit.Sweep), top, bottom float32, body func()) {
	s.wrapping(c, key, false, head, top, bottom, func(ui.Element) { body() })
}

// wrapping is a disclosure whose row may wrap its label (rowSize).
func (s *State) wrapping(c *ui.Context, key string, wrap bool, head func(hovered, open bool, sw *kit.Sweep), top, bottom float32, body func(ui.Element)) {
	open := s.opened(key)
	size := textSize(c)
	col := ui.Column(c.Key(key))
	col.Children(func() {
		t := rowSize(ui.ButtonBase(c), size, wrap).Gap(8).AlignSelf(ui.Start).MaxWidthPercent(100).
			Justify(ui.Start).Expanded(open).Cursor(ui.CursorPointer)
		hovered := t.Hovered() || t.FocusVisible()
		sw := &kit.Sweep{}
		session := s.renderSession
		t.Children(func() { head(hovered, open, sw) }).OnClick(func() { s.toggleFor(session, key) })
		sw.Frame(t)
		if open {
			revealing := s.revealOpen == key
			if revealing {
				s.revealWaiting = false
			}
			rail := Rail(c).Padding(top, 0, bottom, railPad(size))
			rail.Children(func() { body(rail) })
			if revealing {
				col.ScrollIntoView()
				if !s.revealWaiting {
					s.revealOpen = ""
				}
			}
		}
	})
}

// railGap is between the rows on a rail.
const railGap = 8

// Rail is the indented body of a disclosure: a 1 DIP line under the icon.
func Rail(c *ui.Context) ui.Element {
	return ui.Column(c).MarginStart(railMargin(textSize(c))).BorderWidth(0, 0, 0, 1).BorderColor(theme.Of(c).Border).Gap(railGap)
}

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

// detailedTools uses the same concise summary line per consecutive tool run
// as CompactDisplay so both modes share one calm layout, while letting the
// user expand any multi-call summary row to inspect its tools and outputs.
func (s *State) detailedTools(c *ui.Context, calls []Call) {
	runs := detailedSegments(calls)
	s.linkedRows(c, len(runs), func(i int) string { return runs[i][0].ID }, func(i int) {
		run := runs[i]
		if len(run) == 1 {
			s.row(c, run[0])
			return
		}
		head := conciseSummary(c, run)
		s.wrapping(c, "tool-run-"+run[0].ID, false, func(hovered, open bool, sw *kit.Sweep) {
			summary(c, head, hovered, true, open, sw)
		}, 8, 8, func(rail ui.Element) {
			// Only expanded summaries need their per-tool rows.
			kinds := toolKindRuns(run)
			// When a single-tool run grows to multiple tools while expanded,
			// preserve any already-expanded call by opening its new kind group.
			prevKinds := ui.Local(rail, "kind-count", func() int { return len(kinds) })
			if *prevKinds == 1 && len(kinds) > 1 && len(kinds[0]) > 1 {
				for _, call := range kinds[0] {
					if s.opened("tools-" + call.ID) {
						s.setOpen(s.renderSession, "tool-kind-"+kinds[0][0].ID, true)
						break
					}
				}
			}
			*prevKinds = len(kinds)
			if len(kinds) == 1 {
				s.callRows(c, rail, kinds[0])
				return
			}
			kindKey := func(j int) string {
				if len(kinds[j]) == 1 {
					return "tools-" + kinds[j][0].ID
				}
				return "tool-kind-" + kinds[j][0].ID
			}
			s.rows(c, rail, len(kinds), kindKey, func(j int) {
				if kindRun := kinds[j]; len(kindRun) == 1 {
					s.row(c, *kindRun[0])
				} else {
					s.kindGroup(c, kindRun)
				}
			})
		})
	})
}

// kindGroup is a tool's row of several calls: its latest call counting the
// others (toolKindHead), opening to every call's own row.
func (s *State) kindGroup(c *ui.Context, run []*Call) {
	head := toolKindHead(run)
	s.wrapping(c, "tool-kind-"+run[0].ID, false, func(hovered, open bool, sw *kit.Sweep) {
		summary(c, head, hovered, true, open, sw)
	}, 8, 8, func(rail ui.Element) { s.callRows(c, rail, run) })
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

// toolRowEnter brings a call that joins an open group in below the rows
// already there. MyGo shows it in place while the system asks for less motion.
// Only the entry moves: selecting Colors alone keeps later layout changes,
// as a row above opening, instant like the disclosures themselves.
var toolRowEnter = ui.ElementTransition{Duration: 480 * time.Millisecond, Ease: flowEaseInOut, Colors: true, Enter: &ui.Motion{Collapse: true, Blur: 2}}

// rows keeps expanded rows mounted when new calls push them out of the
// latest rows. The rail owns the page of earlier rows. Its rows join as a
// top-level run's do, by a line between icons, in place of the rail's own.
func (s *State) rows(c *ui.Context, rail ui.Element, n int, key func(int) string, render func(int)) {
	rail.BorderWidth(0, 0, 0, 0)
	more := ui.Local(rail, "earlier", func() int { return 0 })
	first := max(0, n-shownRows-*more)
	hidden, additional := 0, first
	var open []int
	for i := first - 1; i >= 0; i-- {
		if s.opened(key(i)) {
			open = append(open, i)
		} else {
			hidden++
			if hidden == earlierPage {
				additional = first - i
			}
		}
	}
	if hidden > 0 {
		s.revealRow(c, "earlier", "chevron-up", i18n.T(c, "tool_rows_earlier", "count", min(hidden, earlierPage)), func() { *more += additional })
	}
	linked := hidden > 0
	draw := func(i int) {
		joined := linked
		linked = true
		ui.Column(c.Key("enter-" + key(i))).Shrink(0).Transition(toolRowEnter).Children(func() {
			if joined {
				connector(c)
			}
			render(i)
		})
	}
	for _, i := range slices.Backward(open) {
		draw(i)
	}
	for i := first; i < n; i++ {
		draw(i)
	}
}

// revealRow is a row-styled control that shows more of the transcript in
// place: earlier rows of a group, or the rest of an output.
func (s *State) revealRow(c *ui.Context, key, icon, label string, click func()) {
	call := Call{Label: label, Icon: icon}
	row := rowSize(ui.ButtonBase(c.Key(key)).Label(label), textSize(c), false).Gap(8).AlignSelf(ui.Start).MaxWidthPercent(100).
		Justify(ui.Start).Cursor(ui.CursorPointer)
	hovered := row.Hovered() || row.FocusVisible()
	sw := &kit.Sweep{}
	row.Children(func() { summary(c, call, hovered, false, false, sw) }).OnClick(click)
}

func (s *State) callRows(c *ui.Context, rail ui.Element, calls []*Call) {
	s.rows(c, rail, len(calls), func(i int) string { return "tools-" + calls[i].ID }, func(i int) { s.row(c, *calls[i]) })
}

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

// row is one call: its body is its output.
func (s *State) row(c *ui.Context, call Call) {
	call = normalizeCallOutput(call)
	// A call whose loaded output has nothing to draw does not open: its
	// row already says all there is.
	card := s.toolCards[s.renderSession][call.ID]
	if call.Background == nil && call.BackgroundDetail == nil && (call.Output == nil || call.Load == nil && card == nil && bare(call) && !pathList(call)) {
		plain(c, "tools-"+call.ID, call)
		return
	}
	s.wrapping(c, "tools-"+call.ID, false, func(hovered, open bool, sw *kit.Sweep) {
		summary(c, call, hovered, true, open, sw)
	}, 4, 8, func(rail ui.Element) {
		visible := (call.Load != nil || call.BackgroundDetail != nil) && rail.InView()
		if call.Load != nil {
			card = nil
			state := ui.Local(rail, "tool-detail", func() disclosureDetail { return disclosureDetail{} })
			if visible {
				if output := state.read(call); output != nil {
					card = s.toolCards[s.renderSession][call.ID]
					value := *output
					if call.Output != nil {
						value.Images = call.Output.Images
						value.Publications = call.Output.Publications
					}
					call.Output = &value
				} else if s.revealOpen == "tools-"+call.ID {
					s.revealWaiting = true
				}
			} else if state.active != nil {
				state.Close()
			}
		}
		var detail BackgroundDetail
		if visible && call.BackgroundDetail != nil {
			detail = call.BackgroundDetail()
		}
		if detail.Output != nil {
			s.output(c, detail.Output, false)
		} else if b := call.Background; b != nil && b.Preview != "" {
			if call.Output == nil || call.Output.Text != b.Preview && call.Output.Failure != b.Preview {
				s.output(c, &Output{Text: b.Preview, Command: true}, false)
			}
		}
		paths := pathList(call)
		if call.Output != nil && (paths || !bare(call)) {
			generated := call.Name == "generate_image" && call.EarlyPreview
			s.renderOutput(c, call.Output, paths, generated)
		}
		if card != nil {
			card(c)
		}
	})
}

// The visible, open rail owns the formatted result. MyGo can keep a focused
// row in the tree offscreen, so the rail also releases its detail when clipped.
type disclosureDetail struct {
	revision string
	active   *bool
	output   *Output
	cancel   func()
}

func (d *disclosureDetail) read(call Call) *Output {
	if d.active == nil || d.revision != call.DetailRevision {
		d.Close()
		active := true
		d.active, d.revision = &active, call.DetailRevision
		d.cancel = call.Load(func(output *Output) {
			if active {
				d.output = output
			}
		})
	}
	if d.output != nil && d.output.AttachCards != nil {
		d.output.AttachCards()
		d.output.AttachCards = nil
	}
	return d.output
}

func (d *disclosureDetail) Close() error {
	if d.active != nil {
		*d.active = false
	}
	if d.cancel != nil {
		d.cancel()
	}
	*d = disclosureDetail{}
	return nil
}

// bare reports an output with nothing to display below its row.
func bare(call Call) bool {
	o := call.Output
	if o.Table != nil || o.Diff != nil || o.Text != "" || o.Copy != nil || len(o.Images) > 0 || len(o.Publications) > 0 || len(o.Notices) > 0 {
		return false
	}
	return o.Failure == ""
}

func failureTone(c *ui.Context, o *Output) ui.Color {
	if o.ToolFailure {
		return theme.Of(c).MutedForeground
	}
	return theme.Of(c).Danger
}

// notice is a line of the output's notes.
func (s *State) notice(c *ui.Context, text string, tone ui.Color) {
	s.span(ui.Text(c, text).FontSize(textSize(c)).Padding(8, 12).TextColor(tone).Selectable(), 0, 8, 12)
}

// output builds a call's result. A path list uses the file links in place
// of the aggregate preview, while retaining other parts of the result.
func (s *State) output(c *ui.Context, o *Output, paths bool) {
	s.renderOutput(c, o, paths, false)
}

func (s *State) renderOutput(c *ui.Context, o *Output, paths, generated bool) {
	p := theme.Of(c)
	size := textSize(c)
	box := ui.Column(c).Gap(4)
	hovered := box.Hovered()
	box.Children(func() {
		if paths {
			for _, path := range uniquePaths(o.Paths) {
				s.pathRow(c, path)
			}
		}
		if o.Failure != "" {
			s.notice(c, o.Failure, failureTone(c, o))
		}
		if o.Table != nil {
			s.table(c, o.Table)
		}
		if o.Diff != nil {
			s.diff(c, o.Diff)
		}
		if !paths && o.Text != "" {
			text := o.Text
			if o.Command {
				text, _ = lastLines(text)
			}
			lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
			full := ui.Local(box, "text-full", func() bool { return false })
			shown, hidden := previewText(lines, *full, o.Command)
			// Long lines wrap within a recessed surface rather than sitting raw on the canvas.
			frame := ui.Column(c.Key("text-frame")).FillWidth().Background(p.Surface).Border(1, p.Separator()).Radius(p.Radius).Padding(8, 10)
			frame.Children(func() {
				el := ui.Text(c, strings.Join(shown, "\n")).Font("monospace").FontSize(size).LineHeight(1.5).
					Selectable().TextColor(p.MutedForeground).PaddingEnd(24)
				s.span(el, 0, 0, 0)
			})
			s.previewToggle(c, "text-more", full, len(lines), hidden)
		}
		if len(o.Publications) > 0 {
			s.publicationLinks(c, o.Publications)
		}
		if len(o.Images) > 0 {
			s.imageList(c, "output-images", o.Images, false, generated)
		}
		for _, n := range o.Notices {
			s.notice(c, n, p.MutedForeground)
		}
		if paths || len(o.Publications) > 0 && o.Copy == nil && o.Text == "" && o.Table == nil && o.Diff == nil {
			return
		}
		b := kit.IconButton(c.Key("copy"), icons.Copy, i18n.T(c, "tool_copy"), 20, false).
			TextColor(p.MutedForeground).Absolute().Top(4).Right(4)
		if !hovered && !b.FocusVisible() {
			b.Opacity(0)
		}
		b.OnClick(func() {
			if o.Copy != nil {
				s.cancelCopy()
				ctx, cancel := context.WithCancel(context.Background())
				s.copyCancel = cancel
				o.Copy(ctx)
				return
			}
			s.copyText(c, copyOf(o))
		})
	})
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

// diff is a file change preview: an outlined box, its header the file name
// and +N −M, its body up to five rows of the diff in Kit's code size. The
// name opens the file as a link of the content does (State.follow) when the
// application opens files.
func (s *State) diff(c *ui.Context, d *Diff) {
	p := theme.Of(c)
	size := textSize(c)
	name := d.Path
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	ui.Column(c).Border(1, p.Border).Radius(p.Radius2xl()).Background(p.Background).Clip().Children(func() {
		ui.Row(c).Height(size+18).PaddingX(12).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).
			TextColor(p.MutedForeground).Children(func() {
			label := ui.Text(c, name).FontSize(size).SingleLine().Shrink(1)
			if s.OpenLink != nil && d.Path != "" {
				session := s.renderSession
				label.Cursor(ui.CursorPointer).OnClick(func() { s.follow(c, session, pathLink(d.Path)) })
			}
			kit.Tooltip(c, label, d.Path)
			ui.Spacer(c)
			ui.Row(c).Gap(6).Shrink(0).Children(func() {
				if d.Added > 0 || d.Removed == 0 {
					ui.Textf(c, "+%d", d.Added).Font("monospace").FontSize(size).TextColor(p.Success)
				}
				if d.Removed > 0 {
					ui.Textf(c, "−%d", d.Removed).Font("monospace").FontSize(size).TextColor(p.Danger)
				}
			})
		})
		// MyGo's diff viewer, unified, fitted to the rows it shows.
		box := ui.Column(c.Key("diff"))
		full := ui.Local(box, "diff-full", func() bool { return false })
		lines, hidden := previewText(d.Lines, *full, false)
		old, new := (&Diff{Lines: lines}).Texts()
		kit.Diff(c, box, old, new, kit.DiffOptions{Language: editor.LanguageFor(d.Path), Fit: true, NoNumbers: true})
		if len(d.Lines) > previewLines {
			ui.Column(c).PaddingX(12).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
				s.previewToggle(c, "diff-more", full, len(d.Lines), hidden)
			})
		}
	})
}

// table scrolls sideways alone. The transcript scrolls vertically through
// all rows of an expanded table.
func (s *State) table(c *ui.Context, t *Table) {
	p := theme.Of(c)
	size := textSize(c)
	box := ui.Column(c).Gap(4)
	full := ui.Local(box, "table-full", func() bool { return false })
	rows := t.Rows
	if !*full {
		rows = rows[:min(len(rows), previewLines)]
	}
	box.Children(func() {
		tableRows(c, p, size, t.Columns, rows)
		s.previewToggle(c, "table-more", full, len(t.Rows), 0)
	})
}

func tableRows(c *ui.Context, p *theme.Palette, size float32, columns []string, rows [][]string) {
	ui.ScrollHorizontal(c).Children(func() {
		cells := func(values []string, head bool) {
			ui.Row(c).Height(size+14).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				for _, v := range values {
					cell := ui.Text(c, v).FontSize(size).SingleLine().Width(180).PaddingX(8)
					kit.Tooltip(c, cell, v)
					if head {
						cell.TextColor(p.MutedForeground)
					}
				}
			})
		}
		cells(columns, true)
		for _, r := range rows {
			cells(r, false)
		}
	})
}

// previewToggle shows the rest of a preview of total lines, hidden of them
// still left out, or returns it to its preview. Shown in full, a text
// longer than expandedLines says how much more Copy holds.
func (s *State) previewToggle(c *ui.Context, key string, full *bool, total, hidden int) {
	if total <= previewLines {
		return
	}
	if *full {
		if hidden > 0 {
			s.notice(c, i18n.T(c, "diff_more_lines", "count", hidden), theme.Of(c).MutedForeground)
		}
		s.revealRow(c, key, "chevron-up", i18n.T(c, "output_show_less"), func() { *full = false })
		return
	}
	s.revealRow(c, key, "chevron-down", i18n.T(c, "output_show_all", "count", total), func() { *full = true })
}

// steps is a task's progress.
func (s *State) steps(c *ui.Context, key string, steps []Step, active bool) {
	done := 0
	for _, st := range steps {
		if st.State == StepCompleted || st.State == StepSkipped {
			done++
		}
	}
	head := Call{Label: i18n.T(c, "task_progress"), Icon: "circle-check", Detail: fmt.Sprintf("%d/%d", done, len(steps)), Running: active}
	// The plan is what the turn works through: it stays open, with no fold,
	// under its count.
	ui.Column(c.Key("progress-" + key)).Children(func() {
		plain(c, "head", head)
		Rail(c).Padding(4, 0, 8, railPad(textSize(c))).Children(func() {
			ui.Scroll(c).MaxHeight(320).PaddingEnd(12).Children(func() { stepRows(c, steps, active, textSize(c), false, false) })
		})
	})
}

// Steps are a task's progress rows: its state's icon and the step, settled
// ones struck through, the step in progress shimmering while active. The
// composer's task capsule shows them, in Kit's 14; the transcript shows
// them in its text size (stepRows).
func Steps(c *ui.Context, steps []Step, active bool) { stepRows(c, steps, active, 14, false, false) }

// QuietSteps are Steps for a summary that lists a whole plan at a glance
// (the session overview): a step to a line of 32 DIPs, cut short with its
// whole text as the tooltip, the settled ones muted but not struck through.
func QuietSteps(c *ui.Context, steps []Step, active, stopped bool) {
	stepRows(c, steps, active, 14, true, stopped)
}

// stepRows are Steps for text of size: each row 32 DIPs at 14 for a step
// of one line, a long step wrapping whole under its first line's icon, or
// cut to its one line in a summary.
func stepRows(c *ui.Context, steps []Step, active bool, size float32, summary, stopped bool) {
	p := theme.Of(c)
	for i, st := range steps {
		// A pending step is an empty circle, so only a settled one shows a
		// check; the current step turns while the run does and is a marked
		// circle otherwise, never a spinner that stands still.
		icon, color := icons.Circle, p.MutedForeground
		switch st.State {
		case StepInProgress:
			if active {
				icon, color = icons.CircleDot, p.Primary
			} else {
				icon, color = icons.CircleDot, p.MutedForeground
			}
		case StepCompleted:
			icon, color = icons.CircleCheck, p.Success
		case StepSkipped:
			icon = icons.Minus
		case StepPaused:
			icon, color = icons.Pause, p.Warning
		case StepBlocked:
			icon, color = icons.TriangleAlert, p.Warning
		case StepFailed:
			icon, color = icons.CircleX, p.Danger
		}
		row := ui.Row(c.Key(i)).Gap(8)
		if summary {
			row.FillWidth().Height(32).PaddingEnd(8).AlignItems(ui.Center)
		} else {
			rowSize(row, size, true).Padding(4, 8, 4, 0)
		}
		row.Children(func() {
			// The mark is level with the first line.
			mark := ui.Box(c.Key("mark")).Shrink(0).Center()
			if !summary {
				mark.Height(rowHeight(size))
			}
			mark.Children(func() {
				if st.State == StepInProgress && active {
					kit.BusySized(c, rowIcon(size)).Label(i18n.T(c, "chat_running"))
				} else {
					ui.Icon(c, icon).FontSize(rowIcon(size)).TextColor(color)
				}
			})
			text := ui.Text(c, st.Text).FontSize(size).Grow(1).Shrink(1).MinWidth(0).TextColor(p.Foreground)
			if st.State == StepCompleted || st.State == StepSkipped {
				text.TextColor(p.MutedForeground)
				if !summary {
					text.Strikethrough()
				}
			}
			if summary {
				level(c, text.SingleLine().Tooltip(st.Text), size, false, st.Text)
				if st.State == StepInProgress && (active || stopped) {
					key, ink := "activity_running", p.Primary
					if stopped {
						key, ink = "turn_cancelled", p.SecondaryInk()
					}
					ui.Text(c, i18n.T(c, key)).FontSize(kit.RowFont).TextColor(ink).Shrink(0).SingleLine()
				}
				return
			}
			level(c, text, size, true, st.Text)
		})
	}
}

// question is the history row of a question the model asked: its prompt, the
// state, and the answers below.
func (s *State) question(c *ui.Context, q *Question) {
	p := theme.Of(c)
	size := textSize(c)
	// The state shows as the icon alone, without a text.
	head := Call{Label: q.Prompt, Icon: "circle-check", Pending: q.State == QuestionPending, wrap: true}
	switch q.State {
	case QuestionPending:
		head.Icon = "bot"
	case QuestionCancelled, QuestionDeclined:
		head.Icon = "circle-x"
	case QuestionInterrupted, QuestionTimedOut:
		head.Icon = "triangle-alert"
	}
	if len(q.Answers) == 0 {
		plain(c, "question-"+q.CallID, head)
		return
	}
	s.wrapping(c, "question-"+q.CallID, true, func(hovered, open bool, sw *kit.Sweep) { summary(c, head, hovered, true, open, sw) }, 4, 8, func(ui.Element) {
		box := ui.Scroll(c).MaxHeight(outputMax(size)).Gap(4)
		box.Children(func() {
			for _, a := range q.Answers {
				ui.Text(c, a).FontSize(size).Selectable().TextColor(p.Foreground)
			}
		})
		s.span(box, 0, 0, 0)
	})
}

// children is the rows of subagent sessions: one row, or a disclosure of
// their marks and count over a row each.
// childCounts counts every ended child as done, whatever its outcome. A
// continued row is superseded by the turn that follows it and is not counted.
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

func (s *State) children(c *ui.Context, kids []Child, actions Actions) {
	if len(kids) == 1 {
		child(c, kids[0], actions)
		return
	}
	p := theme.Of(c)
	size := textSize(c)
	done, total := childCounts(kids)
	queued, stopping, failed := 0, 0, 0
	active := false
	for _, child := range kids {
		if child.Status == ChildFailed {
			failed++
			continue
		}
		if child.Unsynced {
			continue
		}
		switch child.Status {
		case ChildRunning:
			active = true
		case ChildQueued:
			queued++
		case ChildStopping:
			active = true
			stopping++
		}
	}
	label := i18n.T(c, "subagent_count", "completed", done-failed, "total", total)
	states := make([]string, 0, 3)
	if failed > 0 {
		states = append(states, fmt.Sprintf("%s %d", i18n.T(c, "turn_failed"), failed))
	}
	if stopping > 0 {
		states = append(states, fmt.Sprintf("%s %d", i18n.T(c, "chat_stopping"), stopping))
	}
	if queued > 0 {
		states = append(states, fmt.Sprintf("%s %d", i18n.T(c, "turn_queued"), queued))
	}
	if len(states) > 0 {
		label += ", " + strings.Join(states, ", ")
	}
	s.disclosure(c, "children-"+cmp.Or(kids[0].Turn, kids[0].ID), func(hovered, open bool, sw *kit.Sweep) {
		color := activityInk(p, hovered)
		childStack(c, kids, size)
		// Laid out as the sweep draws it, running or not (summary).
		span := ui.Span{Text: label, Size: size, Color: color}
		text := ui.RichText(c, span).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		t := levelSpan(c, text, span, size, false)
		kit.Tooltip(c, t, label)
		if active {
			sw.Text(c, t, span)
		}
		ui.Icon(c, map[bool]*ui.SVG{true: icons.ChevronDown, false: icons.ChevronRight}[open]).FontSize(caretSize(size)).TextColor(color).Shrink(0)
	}, 8, 0, func() {
		ui.Column(c).Gap(8).Children(func() {
			for _, k := range kids {
				child(c, k, actions)
			}
		})
	})
}

// child draws a compact activity row that opens the subagent's session.
func child(c *ui.Context, k Child, actions Actions) {
	p := theme.Of(c)
	size := textSize(c)
	title := k.Title
	if title == "" {
		title = i18n.T(c, "chat_child")
	}
	keys := [...]string{ChildRunning: "chat_running", ChildCompleted: "turn_completed", ChildFailed: "turn_failed",
		ChildInterrupted: "chat_interrupted", ChildCancelled: "turn_cancelled", ChildQueued: "turn_queued",
		ChildStopping: "chat_stopping", ChildContinued: "turn_continued"}
	key := keys[k.Status]
	if k.Unsynced && k.Status.Active() {
		key = "chat_status_unsynced"
	}
	status := i18n.T(c, key)
	identity := cmp.Or(strings.TrimSpace(k.Bot), strings.TrimSpace(k.Model))
	accessibleLabel := title
	if identity != "" && identity != title {
		accessibleLabel += ", " + identity
	}
	if status != "" {
		accessibleLabel += ", " + status
	}
	b := rowSize(ui.ButtonBase(c.Key("child-"+cmp.Or(k.Turn, k.ID))).Label(accessibleLabel), size, false).
		Gap(6).AlignSelf(ui.Start).MaxWidthPercent(100).Justify(ui.Start).Cursor(ui.CursorPointer)
	b.Children(func() {
		if k.Status == ChildContinued {
			ui.Icon(c, icons.ArrowRight).FontSize(rowIcon(size)).TextColor(p.SecondaryInk()).Shrink(0)
		} else {
			childAvatar(c, k, rowIcon(size))
		}
		if !k.Unsynced && (k.Status == ChildRunning || k.Status == ChildStopping) {
			levelSpan(c, kit.Shimmer(c, title, size, p.Foreground).Shrink(1).MinWidth(0), ui.Span{Text: title, Size: size}, size, false)
		} else {
			level(c, ui.Text(c, title).FontSize(size).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.Foreground), size, false, title)
		}
		if identity != "" && identity != title {
			// Fit both labels at natural width. On narrow rows let the
			// longer task title give up more space than the agent name.
			label := ui.Text(c.Key("identity"), identity).FontSize(size).SingleLine().Ellipsis("…").TextColor(p.SecondaryInk()).Shrink(0.65).MinWidth(0)
			level(c, label, size, false, identity)
		}
		statusColor := p.SecondaryInk()
		switch k.Status {
		case ChildFailed, ChildInterrupted:
			statusColor = p.Danger
		case ChildStopping:
			statusColor = p.Warning
		}
		if k.Status != ChildCompleted && (k.Status != ChildRunning || k.Unsynced) {
			ui.Text(c.Key("status"), status).FontSize(size).SingleLine().TextColor(statusColor).Shrink(0)
		}
		if k.Status == ChildFailed || k.Status == ChildInterrupted {
			failedMark(c, size)
		}
	}).OnClick(func() { actions.OpenChild(k.ID) })
	if bot := strings.TrimSpace(k.Bot); bot != "" && bot != title {
		status += "\n" + bot
	}
	if model := strings.TrimSpace(k.Model); model != "" {
		status += "\n" + strings.TrimSpace(model+" "+k.Effort)
	}
	if k.Error != "" && (k.Status == ChildFailed || k.Status == ChildInterrupted) {
		status += "\n" + k.Error
	}
	kit.Tooltip(c, b, status)
}
