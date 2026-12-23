package conversation

import (
	"cmp"
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// rowColor is the color of a row's icon and label, first match winning.
func rowColor(p *theme.Palette, call Call, hovered bool) style.Color {
	switch {
	case call.Failed:
		return p.Danger
	case call.Pending || flagged(call):
		return p.Warning
	}
	return activityInk(p, hovered)
}

func activityInk(p *theme.Palette, hovered bool) style.Color {
	if hovered {
		return p.HeadingInk()
	}
	return p.SecondaryInk()
}

// A scroller snaps its offset to a device pixel at paint time. That can
// leave the row at a fractional pixel even when Bounds reports a whole DIP.
// Icons round to nearest; align them to the same pixel as the text baseline
// (Core Text rounds up, Pango down). Opposite margins preserve row height.
func toolGlyph(c *ui.Context, icon ui.Element, size, glyph float32, wrap bool) {
	var top float32
	if wrap {
		// Icon centers itself even inside a top-aligned row.
		icon.Style(style.AlignSelf(style.Start))
		top = (rowHeight(size) - glyph) / 2
	}
	icon.Style(style.Dynamic(func() style.Attr {
		var shift float32
		switch runtime.GOOS {
		case "darwin":
			// MyGo rounds SVG edges with +.001 and Core Text baselines with -.001.
			shift = .5 - 2e-3
		case "linux":
			shift = -.5
		}
		shift /= c.Scale().Get() * c.Zoom()
		return style.Margin(top+shift, 0, -shift, 0)
	}))
}

// summary builds a row's content: status icon, label, input detail and caret.
// A running row, or one awaiting the model, shimmers its label and detail
// with one band across the row; the icon has none.
func (h *toolHeading) summary(c *ui.Context, call Call) {
	p := theme.Of(c)
	size := textSize(c)
	color := h.ink(rowColor(p, call, false), rowColor(p, call, true))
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
		ic = runningMark(c, size).Style(glyphFade)
	} else {
		ic = ui.Icon(icon).Key(fmt.Sprintf("icon-%s-%t", call.Icon, call.Pending)).Style(style.FontSize(rowIcon(size)), style.Shrink(0), style.TextColor(color)).Style(glyphFade)
	}
	toolGlyph(c, ic, size, rowIcon(size), call.wrap)
	label := call.Label
	if label == "" && call.LabelKey != "" {
		label = i18n.T(c, call.LabelKey)
	}
	shimmer := call.Running && quiet || awaitingModel(call)
	switch {
	case label != "" && (shimmer || !call.wrap):
		// Laid out as the sweep draws it (kit.Sweep.Text), running or not,
		// so the label stays where it is when the row settles.
		span := ui.Span{Text: label, Style: style.Of(style.FontSize(size))}
		t := levelSpan(c, ui.Spans([]ui.Span{span}).Style(style.TextColor(color), style.SingleLine(true), style.Shrink(0)), span, size, call.wrap)
		if shimmer {
			h.sweep.TextBound(c, t, span, color)
		}
	case call.wrap:
		level(c, ui.Text(label).Style(style.FontSize(size), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(color)), size, true, label)
	}
	// A tool's count follows its label, which its calls share, so it stays
	// put as the detail after it changes length with each call.
	if call.count > 1 {
		countMark(c, size, call.count, color)
	}
	detail, code := call.Detail, call.Code
	if skillTool(call.Name) {
		// Keep the original detail as the identity for grouping and counts.
		detail = protocol.SkillDisplayName(detail)
	}
	if detail != "" {
		span := ui.Span{Text: detail, Style: style.Of(style.FontSize(size))}
		if code {
			span.Style = style.Of(span.Style, style.Font("monospace"))
		}
		// Laid out as the sweep draws it, on the label's baseline.
		// A row's new detail, keyed by its text, comes up from a dim start
		// (detailEnter), under its sweep too; a steady one, a concise row's
		// sum, updates in place as it counts.
		fade := !call.steady
		dc := "detail"
		if fade {
			dc = "detail-" + detail
		}
		d := ui.Spans([]ui.Span{span}).Key(dc).Style(style.TextColor(color), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		if fade {
			d.Style(detailEnter)
		} else {
			d.Style(rowGlide)
		}
		d = levelSpan(c, d, span, size, call.wrap)
		if code {
			d.Style(style.MaxWidth(detailMax))
		}
		if shimmer {
			h.sweep.TextBound(c, d, span, color)
		}
	}
	if call.count <= 1 && !call.Running && !call.AwaitingModel {
		metaMark(c, call, size, color)
	}
	if call.Failed {
		failedMark(c, size)
	}
	if h.open != nil {
		ch := ui.Icon(h.chevron).Style(style.FontSize(caretSize(size)), style.Shrink(0), style.TextColor(color))
		toolGlyph(c, ch, size, caretSize(size), call.wrap)
	}
}

// rowSize gives a row the summary's height for text of size: 24 DIPs at
// 14, or, for a label that wraps, the full width, at least that tall, with
// the icon and caret where a row of one line has them, level with
// the first line (kit.LevelTop).
func rowSize(e ui.Element, size float32, wrap bool) ui.Element {
	if wrap {
		return e.Style(style.Width(style.Fill), style.MinHeight(rowHeight(size)), style.Align(style.Start))
	}
	return e.Style(style.Height(rowHeight(size)))
}

// Hover, keyboard focus and disclosure state affect paint only. Rebuilding
// the label here would replay the glyph cross-fade and detail entrance.
type toolHeading struct {
	active func() bool
	open   func() bool
	sweep  kit.Sweep
}

func (h *toolHeading) ink(rest, active style.Color) func() style.Color {
	return func() style.Color {
		if rest != active && h.active() {
			return active
		}
		return rest
	}
}

func (h *toolHeading) chevron() *ui.SVG {
	if h.open() {
		return icons.ChevronDown
	}
	return icons.ChevronRight
}

func toolHead(row ui.Element, open func() bool, head func(*toolHeading)) {
	hover := ui.NewSignal(false)
	active := ui.NewMemo(func() bool { return hover.Get() || row.FocusVisible() })
	row.OnHover(hover.Set).Children(func() {
		ui.Dynamic(func() {
			h := &toolHeading{active: active.Get, open: open}
			head(h)
			h.sweep.Frame(row)
		})
	})
}

// plain is a row without details: no caret.
func plain(c *ui.Context, key any, call Call) {
	boundPlain(c, key, call.wrap, func() Call { return call })
}

func boundPlain(c *ui.Context, key any, wrap bool, read func() Call) {
	row := rowSize(ui.Row().Key(key), textSize(c), wrap).Style(style.Gap(8), style.MaxWidth(style.Fill))
	if !wrap {
		row.Style(style.AlignSelf(style.Start))
	}
	toolHead(row, nil, func(h *toolHeading) { h.summary(c, read()) })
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
	row := rowSize(ui.ButtonBase().Key(path).Label(path), textSize(c), false).Style(style.Gap(8), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Justify(style.Start), style.Cursor(style.CursorPointer))
	toolHead(row, nil, func(h *toolHeading) { h.summary(c, call) })
	row.OnClick(func() { s.follow(c, session, pathLink(path)) })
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
		row := rowSize(ui.ButtonBase().Key(file.ID).Label(file.Path), textSize(c), false).Style(style.Gap(8), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Justify(style.Start), style.Cursor(style.CursorPointer))
		row.Children(func() {
			ui.Image(icons.FileTypeIcon(file.Path)).Fit(ui.Contain).Style(style.Size(16))
			ui.Text(file.Path).Style(style.FontSize(textSize(c)), style.SingleLine(true), style.TextColor(theme.Of(c).Primary))
		}).OnClick(func() {
			if file.Kind == OtherFile && !file.Document {
				actions.FileAction(file, Reveal)
			} else {
				actions.OpenFile(file)
			}
		})
	}
}

// An event may mount a previously closed rail after the transcript has
// finished building, or while a different split is rendering.
func (s *State) contentScope() func(func()) {
	slot, session, cache := s.renderSlot, s.renderSession, s.cache
	return func(build func()) {
		previousSlot, previousSession, previousCache := s.renderSlot, s.renderSession, s.cache
		s.renderSlot, s.renderSession, s.cache = slot, session, cache
		defer func() { s.renderSlot, s.renderSession, s.cache = previousSlot, previousSession, previousCache }()
		build()
	}
}

func (s *State) disclosureState(key string) (*ui.Signal[bool], func()) {
	session := s.renderSession
	open := ui.NewSignal(s.opened(key))
	return open, func() { s.toggleFor(session, key); open.Set(s.opened(key)) }
}

// wrapping is a disclosure whose row may wrap its label (rowSize).
func (s *State) wrapping(c *ui.Context, key string, wrap bool, head func(*toolHeading), top, bottom float32, body func(ui.Element)) {
	open, toggle := s.disclosureState(key)
	scope := s.contentScope()
	size := textSize(c)
	col := ui.Column().Key(key)
	col.Children(func() {
		t := rowSize(ui.ButtonBase(), size, wrap).Style(style.Gap(8), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Expanded(open).OnClick(toggle)
		toolHead(t, open.Get, head)
		ui.Dynamic(func() {
			if !open.Get() {
				return
			}
			revealing := s.revealOpen == key
			if revealing {
				s.revealWaiting = false
			}
			rail := Rail(c).Style(style.Padding(top, 0, bottom, railPad(size)))
			rail.Children(func() { scope(func() { body(rail) }) })
			if revealing {
				col.ScrollIntoView(ui.ScrollIntoViewOptions{})
				if !s.revealWaiting {
					s.revealOpen = ""
				}
			}
		})
	})
}

// Rail is the indented body of a disclosure: a 1 DIP line under the icon.
func Rail(c *ui.Context) ui.Element {
	return ui.Column().Style(style.MarginStart(railMargin(textSize(c))), style.BorderWidth(0, 0, 0, 1), style.BorderColor(theme.Of(c).Border), style.Gap(railGap))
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
		s.wrapping(c, "tool-run-"+run[0].ID, false, func(h *toolHeading) {
			h.summary(c, conciseSummary(c, run))
		}, 8, 8, func(rail ui.Element) {
			s.toolRunBody(c, rail, func() []Call { return run })
		})
	})
}

func (s *State) toolRunBody(c *ui.Context, rail ui.Element, read func() []Call) {
	// Group only while open. Keep each disclosure and its page alive as
	// more calls arrive and as individual commands finish.
	s.rows(c, rail, func() [][]*Call {
		kinds := toolKindRuns(read())
		if len(kinds) == 1 {
			return individualCalls(kinds[0])
		}
		return kinds
	})
}

func individualCalls(calls []*Call) [][]*Call {
	rows := make([][]*Call, len(calls))
	for i := range calls {
		rows[i] = calls[i : i+1 : i+1]
	}
	return rows
}

// DynamicOn builds a replacement before disposing the previous rail. Only
// rails that are still mounted can supply an append boundary, so opening a
// disclosure or returning to a scrolled-out row never animates its history.
type toolRailKey struct {
	window               *ui.Context
	state                *State
	slot, session, first string
}

type toolRailEnd struct {
	count int
	last  string
}

var mountedToolRails = make(map[toolRailKey]*toolRailEnd)

func (s *State) toolAppendStart(c *ui.Context, n int, key func(int) string) int {
	if n == 0 {
		return 0
	}
	id := toolRailKey{c, s, s.renderSlot, s.renderSession, key(0)}
	prev := mountedToolRails[id]
	end := &toolRailEnd{n, key(n - 1)}
	mountedToolRails[id] = end
	ui.OnCleanup(func() {
		if mountedToolRails[id] == end {
			delete(mountedToolRails, id)
		}
	})
	if prev != nil && prev.count < n && key(prev.count-1) == prev.last {
		return prev.count
	}
	return n
}

// Clip only during entry. A persistent height transition would animate
// ordinary disclosure changes and move the following rows on hover.
func toolRowEnter(c *ui.Context, row ui.Element) {
	// Only the entry animation uses this initial height. The row itself is live.
	h := rowHeight(ui.Untrack(func() float32 { return textSize(c) }))
	arrival := ui.NewAnimated(0, ui.Animation{Duration: 480 * time.Millisecond, Ease: flowEaseInOut})
	arrival.Set(1)
	row.Style(style.Dynamic(func() style.Attr {
		if arrival.Settled() {
			return style.Of()
		}
		return style.Of(style.Overflow(style.Clip), style.Height(h*arrival.Get()))
	}))
}

// rows keeps expanded rows mounted when new calls push them out of the
// latest rows. The rail owns the page of earlier rows. Its rows join as a
// top-level run's do, by a line between icons, in place of the rail's own.
func (s *State) rows(c *ui.Context, rail ui.Element, read func() [][]*Call) {
	rail.Style(style.BorderWidth(0, 0, 0, 0))
	scope := s.contentScope()
	groups := ui.NewMemoFunc(read, nil)
	type entry struct {
		index int
		key   string
	}
	order := ui.NewMemoFunc(func() []entry {
		rows := groups.Get()
		keys := make([]entry, len(rows))
		for i, group := range rows {
			prefix := "tools-"
			if len(group) > 1 {
				prefix = "tool-kind-"
			}
			keys[i] = entry{i, prefix + group[0].ID}
		}
		return keys
	}, slices.Equal[[]entry])
	initial := order.Peek()
	joining := s.toolAppendStart(c, len(initial), func(i int) string { return initial[i].key })
	// When a single-tool run gains another kind, keep its previously
	// expanded calls visible below the newly created kind disclosure.
	ui.Watch(func() string {
		keys := order.Get()
		if len(keys) > 0 && strings.HasPrefix(keys[0].key, "tool-kind-") {
			return keys[0].key
		}
		return ""
	}, func(key, _ string) {
		if key == "" {
			return
		}
		for _, call := range groups.Peek()[0] {
			if s.opened("tools-" + call.ID) {
				scope(func() { s.setOpen(s.renderSession, key, true) })
				break
			}
		}
	})
	// Without an explicit request, track the latest page. After a request,
	// pin its first index so appends cannot make the earlier calls disappear.
	start := ui.NewSignal(-1)
	type page struct {
		entries         []entry
		hidden, earlier int
	}
	shown := ui.NewMemoFunc(func() page {
		keys := order.Get()
		first := max(0, len(keys)-shownRows)
		if requested := start.Get(); requested >= 0 {
			first = min(first, requested)
		}
		var p page
		for i := first - 1; i >= 0; i-- {
			if s.opened(keys[i].key) {
				p.entries = append(p.entries, keys[i])
				continue
			}
			p.hidden++
			if p.hidden == earlierPage {
				p.earlier = i
			}
		}
		slices.Reverse(p.entries)
		p.entries = append(p.entries, keys[first:]...)
		return p
	}, func(a, b page) bool {
		return a.hidden == b.hidden && a.earlier == b.earlier && slices.Equal(a.entries, b.entries)
	})
	ui.Dynamic(func() {
		p := shown.Get()
		if p.hidden > 0 {
			s.revealRow(c, "earlier", "chevron-up", i18n.T(c, "tool_rows_earlier", "count", min(p.hidden, earlierPage)), func() { start.Set(p.earlier) })
		}
	})
	ui.For(func() []entry { return shown.Get().entries }, func(e entry) entry { return e }, func(e entry) {
		row := ui.Column().Key("enter-" + e.key).Style(style.Shrink(0))
		if e.index >= joining && !ui.Untrack(func() bool { return c.Preferences().ReduceMotion }) {
			toolRowEnter(c, row)
		}
		row.Children(func() {
			joined := ui.NewMemo(func() bool { p := shown.Get(); return p.hidden > 0 || len(p.entries) > 0 && p.entries[0] != e })
			ui.Dynamic(func() {
				if joined.Get() {
					connector(c)
				}
			})
			group := toolRowBinding(func() []*Call {
				keys := order.Get()
				if e.index >= len(keys) || keys[e.index] != e {
					return nil
				}
				return groups.Get()[e.index]
			}, func(x, y *Call) bool { return sameCall(*x, *y) }, func(src []*Call) []*Call {
				calls := make([]Call, len(src))
				dst := make([]*Call, len(src))
				for i, call := range src {
					calls[i] = *call
					dst[i] = &calls[i]
				}
				return dst
			})
			ui.Dynamic(func() {
				scope(func() {
					if strings.HasPrefix(e.key, "tool-kind-") {
						s.kindGroup(c, e.key, group)
						return
					}
					if run := group(); len(run) == 1 {
						s.row(c, *run[0])
					}
				})
			})
		})
	})
}

// revealRow is a row-styled control that shows more of the transcript in
// place: earlier rows of a group, or the rest of an output.
func (s *State) revealRow(c *ui.Context, key, icon, label string, click func()) {
	call := Call{Label: label, Icon: icon}
	row := rowSize(ui.ButtonBase().Key(key).Label(label), textSize(c), false).Style(style.Gap(8), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Justify(style.Start), style.Cursor(style.CursorPointer))
	toolHead(row, nil, func(h *toolHeading) { h.summary(c, call) })
	row.OnClick(click)
}

// A keyed turn outlives the projection that builds its visible rails. MyGo
// mounts the replacement before disposing the old rail, so the same command
// revision can hand off both a pending read and its delivered result.
type toolRead struct {
	revision string
	rail     ui.Element
	result   *ui.Signal[*Output]
	cancel   func()
}

func (cache *turnCache) visibleDetail(rail ui.Element, call Call) func() bool {
	visible := rail.InView(ui.InViewOptions{})
	if call.Load == nil || cache == nil {
		return visible.Get
	}
	if cache.details == nil {
		cache.details = make(map[string]*toolRead)
	}
	reads := cache.details
	if prev := reads[call.ID]; prev != nil && prev.revision == call.DetailRevision {
		prev.rail = rail
		// InView starts false until the first layout. Keep an already visible
		// output in the layout while its replacement is measured.
		first := ui.NewSignal(true)
		ui.AfterFrame(func() { first.Set(false) })
		return func() bool { return visible.Get() || first.Get() }
	}
	return visible.Get
}

func (cache *turnCache) readDetail(rail ui.Element, call Call) *ui.Signal[*Output] {
	var reads map[string]*toolRead
	if cache != nil {
		reads = cache.details
	}
	read := reads[call.ID]
	if read == nil || read.rail != rail {
		read = &toolRead{revision: call.DetailRevision, rail: rail}
		if reads != nil {
			reads[call.ID] = read
		}
		// A cache hit can deliver synchronously while the rail is being built.
		var initial *Output
		read.cancel = call.Load(func(output *Output) {
			if read.result == nil {
				initial = output
			} else if read.rail.Valid() {
				read.result.Set(output)
			}
		})
		read.result = ui.NewSignal(initial)
	}
	ui.OnCleanup(func() {
		if read.rail != rail {
			return
		}
		read.rail = ui.Element{}
		if reads[call.ID] == read {
			delete(reads, call.ID)
		}
		if read.cancel != nil {
			read.cancel()
		}
	})
	return read.result
}

// row is one call: its body is its output.
func (s *State) row(c *ui.Context, call Call) {
	if call.ConfigureMCP && s.OpenMCP != nil {
		session, open := s.renderSession, s.OpenMCP
		ui.Row().Key("mcp-"+call.ID).Style(style.Align(style.Start), style.Gap(8), style.MaxWidth(style.Fill)).Children(func() {
			ui.Column().Style(style.MinWidth(0), style.Shrink(1)).Children(func() { s.toolRow(c, call) })
			kit.Action(c, icons.Settings2, i18n.T(c, "plugins_configure")+" "+call.Detail, false).Key("configure").OnClick(func() { open(c, session, call.Detail) })
		})
		return
	}
	s.toolRow(c, call)
}

func (s *State) toolRow(c *ui.Context, call Call) {
	call = normalizeCallOutput(call)
	// A call whose loaded output has nothing to draw does not open: its
	// row already says all there is.
	card := s.toolCards[s.renderSession][call.ID]
	if call.Background == nil && call.BackgroundDetail == nil && (call.Output == nil || call.Load == nil && card == nil && bare(call) && !pathList(call)) {
		plain(c, "tools-"+call.ID, call)
		return
	}
	s.wrapping(c, "tools-"+call.ID, false, func(h *toolHeading) {
		h.summary(c, call)
	}, 4, 8, func(rail ui.Element) {
		scope := s.contentScope()
		if call.Load == nil && call.BackgroundDetail == nil {
			s.callOutput(c, call, card, false)
			return
		}
		cache := s.cache
		visible := cache.visibleDetail(rail, call)
		if s.revealOpen == "tools-"+call.ID && call.Load != nil {
			s.revealWaiting = true
		}
		// The rail, not the window, owns the load. Clip and unmount both cancel
		// it. The callback may deliver immediately, or later on the UI thread.
		ui.Show(visible, func() {
			if call.Load == nil {
				ui.Dynamic(func() { scope(func() { s.callOutput(c, call, card, true) }) })
				return
			}
			result := cache.readDetail(rail, call)
			ui.Dynamic(func() {
				output := result.Get()
				scope(func() {
					if output == nil {
						s.callOutput(c, call, nil, true)
						return
					}
					if output.AttachCards != nil {
						output.AttachCards()
						output.AttachCards = nil
					}
					current, value := call, *output
					if call.Output != nil {
						value.Images = call.Output.Images
						value.Publications = call.Output.Publications
					}
					current.Output = &value
					s.callOutput(c, current, s.toolCards[s.renderSession][call.ID], true)
					if s.revealOpen == "tools-"+call.ID {
						rail.ScrollIntoView(ui.ScrollIntoViewOptions{})
						s.revealOpen, s.revealWaiting = "", false
					}
				})
			})
		}, func() {
			ui.Dynamic(func() { scope(func() { s.callOutput(c, call, nil, false) }) })
		})
	})
}

func (s *State) callOutput(c *ui.Context, call Call, card func(*ui.Context), visible bool) {
	background := func(detail BackgroundDetail) {
		if detail.Output != nil {
			s.output(c, detail.Output, false)
		} else if b := call.Background; b != nil && b.Preview != "" {
			if call.Output == nil || call.Output.Text != b.Preview && call.Output.Failure != b.Preview {
				s.output(c, &Output{Text: b.Preview, Command: true}, false)
			}
		}
	}
	if visible && call.BackgroundDetail != nil {
		// The visible branch owns the listener and its cleanup. A ready signal
		// replaces just the background preview, not the call output or card.
		scope := s.contentScope()
		ui.Dynamic(func() {
			scope(func() { background(call.BackgroundDetail()) })
		})
	} else {
		background(BackgroundDetail{})
	}
	paths := pathList(call)
	if call.Output != nil && (paths || !bare(call)) {
		s.renderOutput(c, call, paths)
	}
	if card != nil {
		card(c)
	}
}

func failureTone(c *ui.Context, o *Output) style.Color {
	if o.ToolFailure {
		return theme.Of(c).MutedForeground
	}
	return theme.Of(c).Danger
}

// notice is a line of the output's notes. Like command text, it inherits
// the turn's selection scope so its selection reaches Quote and New chat.
func (s *State) notice(c *ui.Context, text string, tone style.Color) {
	s.span(ui.Text(text).Style(style.FontSize(textSize(c)), style.Padding(8, 12), style.TextColor(tone)), 0, 8, 12)
}

func (s *State) renderOutput(c *ui.Context, call Call, paths bool) {
	o := call.Output
	generated := call.Name == "generate_image"
	p := theme.Of(c)
	size := textSize(c)
	box := ui.Column().Style(style.Gap(4))
	hovered := ui.NewSignal(false)
	box.OnHover(hovered.Set)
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
			// Long lines wrap within a recessed surface rather than sitting raw on the canvas.
			frame := ui.Column().Key("text-frame").Style(style.Width(style.Fill), style.Background(p.Surface), style.BorderWidth(1), style.BorderColor(p.Separator()), style.Radius(p.Radius), style.Padding(8, 10))
			const leading = 1.5
			appearance := style.Of(style.Font("monospace"), style.FontSize(size), style.LineHeight(leading), style.TextColor(p.MutedForeground), style.PaddingEnd(24))
			if generated {
				frame.Children(func() {
					body := ui.Text(strings.TrimSuffix(o.Text, "\n")).Style(appearance)
					s.span(body, 0, 0, 0)
					s.imagePromptFold(c, call.ID, body, size*leading)
				})
			} else {
				text := o.Text
				if skillTool(call.Name) {
					text = skillResultText(text)
				}
				if o.Command {
					text, _ = lastLines(text)
				}
				lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
				full := ui.NewSignal(false)
				frame.Children(func() {
					body := ui.Text(func() string {
						shown, _ := previewText(lines, full.Get(), o.Command)
						return strings.Join(shown, "\n")
					}).Style(appearance)
					s.span(body, 0, 0, 0)
				})
				_, hidden := previewText(lines, true, o.Command)
				s.previewToggle(c, "text-more", full, len(lines), hidden)
			}
		}
		if len(o.Publications) > 0 {
			s.publicationLinks(c, o.Publications)
		}
		if len(o.Images) > 0 {
			s.imageList(c, "output-images", o.Images, false, generated && call.EarlyPreview)
		}
		for _, n := range o.Notices {
			s.notice(c, n, p.MutedForeground)
		}
		if paths || len(o.Publications) > 0 && o.Copy == nil && o.Text == "" && o.Table == nil && o.Diff == nil {
			return
		}
		b := kit.IconButton(c, icons.Copy, i18n.T(c, "tool_copy"), 20, false).Style(style.TextColor(p.MutedForeground), style.Position(style.Absolute), style.Top(4), style.Right(4))
		b.Style(style.Opacity(func() float32 {
			if hovered.Get() || b.FocusVisible() {
				return 1
			}
			return 0
		}))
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

// Image prompts are often one long paragraph. Keep its text and the image
// gallery mounted while the label and line clamp follow this call alone.
func (s *State) imagePromptFold(c *ui.Context, id string, body ui.Element, line float32) {
	const lines = 3
	key, session := "image-prompt-"+id, s.renderSession
	open := ui.NewSignal(s.opened(key))
	body.Style(style.Shrink(0), style.When(func() bool { return !open.Get() }, style.MaxLines(lines), style.Ellipsis("…")))
	cut, size := body.Truncated(), body.Size()
	// The expanded paragraph no longer reports truncation. Its measured
	// height also tells us when a wider pane fits the whole prompt.
	fits := func() bool { return !cut.Get() && size.Get().Height <= (lines+0.5)*line }
	label := func() string {
		if open.Get() {
			return i18n.T(c, "message_collapse")
		}
		return i18n.T(c, "message_expand")
	}
	button := ui.ButtonBase().Key("prompt-fold").Label(label).Expanded(open).Hidden(fits)
	quiet(c, kit.GhostLook(c, button, false)).Style(style.AlignSelf(style.Start), style.Height(28), style.PaddingX(8), style.Gap(4)).Children(func() {
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		ui.Icon(func() *ui.SVG {
			if open.Get() {
				return icons.ChevronUp
			}
			return icons.ChevronDown
		}).Style(style.FontSize(kit.IconFont))
	}).OnClick(func() {
		next := !open.Peek()
		s.setOpen(session, key, next)
		open.Set(next)
	})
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
	ui.Column().Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.Radius2xl()), style.Background(p.Background), style.Overflow(style.Clip)).Children(func() {
		ui.Row().Style(style.Height(size+18), style.PaddingX(12), style.Gap(8), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Border), style.TextColor(p.MutedForeground)).Children(func() {
			label := ui.Text(name).Style(style.FontSize(size), style.SingleLine(true), style.Shrink(1))
			if s.OpenLink != nil && d.Path != "" {
				session := s.renderSession
				label.Style(style.Cursor(style.CursorPointer)).OnClick(func() { s.follow(c, session, pathLink(d.Path)) })
			}
			kit.Tooltip(c, label, d.Path)
			ui.Spacer()
			ui.Row().Style(style.Gap(6), style.Shrink(0)).Children(func() {
				if d.Added > 0 || d.Removed == 0 {
					ui.Textf("+%d", d.Added).Style(style.Font("monospace"), style.FontSize(size), style.TextColor(p.Success))
				}
				if d.Removed > 0 {
					ui.Textf("−%d", d.Removed).Style(style.Font("monospace"), style.FontSize(size), style.TextColor(p.Danger))
				}
			})
		})
		// MyGo's diff viewer, unified, fitted to the rows it shows.
		box := ui.Column().Key("diff")
		full := ui.NewSignal(false)
		type sides struct{ old, new string }
		diff := ui.NewMemo(func() sides {
			lines, _ := previewText(d.Lines, full.Get(), false)
			old, new := (&Diff{Lines: lines}).Texts()
			return sides{old, new}
		})
		kit.Diff(c, box, func() string { return diff.Get().old }, func() string { return diff.Get().new }, kit.DiffOptions{Language: editor.LanguageFor(d.Path), Fit: true, NoNumbers: true})
		_, hidden := previewText(d.Lines, true, false)
		if len(d.Lines) > previewLines {
			ui.Column().Style(style.PaddingX(12), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border)).Children(func() {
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
	box := ui.Column().Style(style.Gap(4))
	full := ui.NewSignal(false)
	box.Children(func() {
		ui.Dynamic(func() {
			rows := t.Rows
			if !full.Get() {
				rows = rows[:min(len(rows), previewLines)]
			}
			tableRows(c, p, size, t.Columns, rows)
		})
		s.previewToggle(c, "table-more", full, len(t.Rows), 0)
	})
}

func tableRows(c *ui.Context, p *theme.Palette, size float32, columns []string, rows [][]string) {
	ui.Column().Style(style.Overflow(style.ScrollX)).Children(func() {
		cells := func(values []string, head bool) {
			ui.Row().Style(style.Height(size+14), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Border)).Children(func() {
				for _, v := range values {
					cell := ui.Text(v).Style(style.FontSize(size), style.SingleLine(true), style.Width(180), style.PaddingX(8))
					kit.Tooltip(c, cell, v)
					if head {
						cell.Style(style.TextColor(p.MutedForeground))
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
func (s *State) previewToggle(c *ui.Context, key string, full *ui.Signal[bool], total, hidden int) {
	if total <= previewLines {
		return
	}
	ui.Dynamic(func() {
		if !full.Get() {
			s.revealRow(c, key, "chevron-down", i18n.T(c, "output_show_all", "count", total), func() { full.Set(true) })
			return
		}
		if hidden > 0 {
			s.notice(c, i18n.T(c, "diff_more_lines", "count", hidden), theme.Of(c).MutedForeground)
		}
		s.revealRow(c, key, "chevron-up", i18n.T(c, "output_show_less"), func() { full.Set(false) })
	})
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
	ui.Column().Key("progress-" + key).Children(func() {
		plain(c, "head", head)
		Rail(c).Style(style.Padding(4, 0, 8, railPad(textSize(c)))).Children(func() {
			ui.ScrollView().Style(style.MaxHeight(320), style.PaddingEnd(12)).Children(func() { stepRows(c, steps, active, textSize(c), false, false) })
		})
	})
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
		row := ui.Row().Key(i).Style(style.Gap(8))
		if summary {
			row.Style(style.Width(style.Fill), style.Height(32), style.PaddingEnd(8), style.Align(style.Center))
		} else {
			rowSize(row, size, true).Style(style.Padding(4, 8, 4, 0))
		}
		row.Children(func() {
			// The mark is level with the first line.
			mark := ui.Box().Key("mark").Style(style.Shrink(0), style.Align(style.Center), style.Justify(style.Center))
			if !summary {
				mark.Style(style.Height(rowHeight(size)))
			}
			mark.Children(func() {
				if st.State == StepInProgress && active {
					kit.BusySized(c, rowIcon(size)).Label(i18n.T(c, "chat_running"))
				} else {
					ui.Icon(icon).Style(style.FontSize(rowIcon(size)), style.TextColor(color))
				}
			})
			text := ui.Text(st.Text).Style(style.FontSize(size), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
			if st.State == StepCompleted || st.State == StepSkipped {
				text.Style(style.TextColor(p.MutedForeground))
				if !summary {
					text.Style(style.Strikethrough(true))
				}
			}
			if summary {
				level(c, text.Style(style.SingleLine(true)).Tooltip(st.Text), size, false, st.Text)
				if st.State == StepInProgress && (active || stopped) {
					key, ink := "activity_running", p.Primary
					if stopped {
						key, ink = "turn_cancelled", p.SecondaryInk()
					}
					ui.Text(i18n.T(c, key)).Style(style.FontSize(kit.RowFont), style.TextColor(ink), style.Shrink(0), style.SingleLine(true))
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
	s.wrapping(c, "question-"+q.CallID, true, func(h *toolHeading) { h.summary(c, head) }, 4, 8, func(ui.Element) {
		box := ui.ScrollView().Style(style.MaxHeight(outputMax(size)), style.Gap(4))
		box.Children(func() {
			for _, a := range q.Answers {
				ui.Text(a).Style(style.FontSize(size), style.TextColor(p.Foreground))
			}
		})
		s.span(box, 0, 0, 0)
	})
}

// children is the rows of subagent sessions: one row, or a disclosure of
// their marks and count over a row each.
// childCounts counts every ended child as done, whatever its outcome. A
// continued row is superseded by the turn that follows it and is not counted.

func (s *State) children(c *ui.Context, kids []Child, actions Actions) {
	cache := s.cache
	if len(kids) == 1 {
		cache.childRow(c, kids[0], actions)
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
	s.disclosure(c, "children-"+cmp.Or(kids[0].Turn, kids[0].ID), func(h *toolHeading) {
		color := h.ink(activityInk(p, false), activityInk(p, true))
		childStack(c, kids, size, cache)
		// Laid out as the sweep draws it, running or not (summary).
		span := ui.Span{Text: label, Style: style.Of(style.FontSize(size))}
		text := ui.Spans([]ui.Span{span}).Style(style.TextColor(color), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		t := levelSpan(c, text, span, size, false)
		kit.Tooltip(c, t, label)
		if active {
			h.sweep.TextBound(c, t, span, color)
		}
		ui.Icon(h.chevron).Style(style.FontSize(caretSize(size)), style.TextColor(color), style.Shrink(0))
	}, 8, 0, func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			for _, k := range kids {
				cache.childRow(c, k, actions)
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
	b := rowSize(ui.ButtonBase().Key("child-"+cmp.Or(k.Turn, k.ID)).Label(accessibleLabel), size, false).Style(style.Gap(6), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Justify(style.Start), style.Cursor(style.CursorPointer))
	b.Children(func() {
		if k.Status == ChildContinued {
			ui.Icon(icons.ArrowRight).Style(style.FontSize(rowIcon(size)), style.TextColor(p.SecondaryInk()), style.Shrink(0))
		} else {
			childAvatar(c, k, rowIcon(size))
		}
		if !k.Unsynced && (k.Status == ChildRunning || k.Status == ChildStopping) {
			levelSpan(c, kit.Shimmer(c, title, size, p.Foreground).Style(style.Shrink(1), style.MinWidth(0)), ui.Span{Text: title, Style: style.FontSize(size)}, size, false)
		} else {
			level(c, ui.Text(title).Style(style.FontSize(size), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground)), size, false, title)
		}
		if identity != "" && identity != title {
			// Fit both labels at natural width. On narrow rows let the
			// longer task title give up more space than the agent name.
			label := ui.Text(identity).Key("identity").Style(style.FontSize(size), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.SecondaryInk()), style.Shrink(0.65), style.MinWidth(0))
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
			ui.Text(status).Key("status").Style(style.FontSize(size), style.SingleLine(true), style.TextColor(statusColor), style.Shrink(0))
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
