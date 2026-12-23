package conversation

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// runningMark stands in a running row for its icon: a small turning ring.
func runningMark(c *ui.Context, size float32) ui.Element {
	box := ui.Box().Key("running").Style(st.Size(rowIcon(size)), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center))
	box.Children(func() { kit.SpectrumRing(c, "ring", rowIcon(size)-3, 1.5, 900*time.Millisecond, false) })
	return box
}

// failedMark follows a failed row's text: a cross in a tinted disc, so the
// row's outcome reads without words.
func failedMark(c *ui.Context, size float32) {
	p := theme.Of(c)
	d := rowIcon(size)
	ui.Box().Key("failed").Style(st.Size(d), st.Radius(d/2), st.Shrink(0), st.Background(p.Danger.Alpha(0.16))).Style(rowGlide).Style(st.Align(st.Center), st.Justify(st.Center)).Children(func() {
		ui.Icon(icons.Close).Style(st.FontSize(d*0.62), st.TextColor(p.Danger))
	})
}

// countMark follows a tool's row that stands for n calls of it.
func countMark(c *ui.Context, size float32, n int, color func() st.Color) {
	// A count ticks in place, as a counter does.
	ui.Text(fmt.Sprintf("×%d", n)).Key("count").Style(st.FontSize(size), st.SingleLine(true), st.Shrink(0), st.TextColor(color)).Style(rowGlide)
}

// linkedRows lays out a run of tool rows, each after the first joined to
// the one above by a short line between their icons, and each new row
// entering below the others.
func (s *State) linkedRows(c *ui.Context, n int, key func(int) string, render func(int)) {
	ui.Column().Style(st.Gap(railGap)).Children(func() {
		for i := 0; i < n; i++ {
			ui.Column().Key("link-" + key(i)).Style(st.Shrink(0)).Children(func() {
				if i > 0 {
					connector(c)
				}
				render(i)
			})
		}
	})
}

// connector joins the row it heads to the row above, railGap away: a line
// from 2 DIPs under the previous icon to 2 above this one.
func connector(c *ui.Context) {
	size := textSize(c)
	inset := (rowHeight(size) - rowIcon(size)) / 2
	ui.Box().Key("connector").Style(st.Position(st.Absolute), st.Left(railMargin(size)), st.Top(-(railGap+inset)+2)).Style(st.Width(1), st.Height(railGap+2*inset-4), st.Background(theme.Of(c).Foreground.Alpha(0.14))).PassThrough(true)
}

// conciseTools draws calls for concise display (State.CompactDisplay): each
// run of consecutive calls, whatever their tools, is one row that sums up
// its work ("Explored: read 5 files, searched 3 times"); a terminal call (a
// question, a plan review) keeps a row of its own. Only publications open
// so a user can inspect a deliverable without leaving concise display.
func (s *State) conciseTools(c *ui.Context, calls []Call) {
	runs := conciseSegments(calls)
	s.linkedRows(c, len(runs), func(i int) string { return runs[i][0].ID }, func(i int) {
		s.conciseToolRow(c, runs[i])
	})
}

func (s *State) conciseToolRow(c *ui.Context, run []Call) {
	if len(run) == 1 && previewableOutput(run[0]) {
		s.row(c, run[0])
		return
	}
	if len(run) == 1 && run[0].Terminal {
		head := run[0]
		head.wrap = false
		head.Output, head.Load, head.BackgroundDetail = nil, nil, nil
		plain(c, "concise-"+head.ID, head)
		return
	}
	plain(c, "concise-"+run[0].ID, conciseSummary(c, run))
}

// detailedSegments splits calls for detailed display: consecutive groupable,
// non-pending calls share one expandable summary row, while terminal,
// standalone, and pending-approval calls keep rows of their own.
func detailedSegments(calls []Call) [][]Call {
	return callSegments(calls, func(call *Call) bool { return groupable(*call) && !call.Pending })
}

// Rows borrow the frame's immutable calls. Cap each segment at its own end so
// appending to one row can never overwrite a following row or approval.
func callSegments(calls []Call, joinable func(*Call) bool) [][]Call {
	var runs [][]Call
	start := 0
	for i := range calls {
		if joinable(&calls[i]) {
			continue
		}
		if start < i {
			runs = append(runs, calls[start:i:i])
		}
		runs = append(runs, calls[i:i+1:i+1])
		start = i + 1
	}
	if start < len(calls) {
		runs = append(runs, calls[start:len(calls):len(calls)])
	}
	return runs
}

func previewableOutput(call Call) bool {
	return call.ConfigureMCP || call.Output != nil && (len(call.Output.Publications) != 0 || call.EarlyPreview && len(call.Output.Images) != 0)
}

// conciseSegments splits calls into runs of consecutive calls, a terminal
// call standing alone. A run keeps its first call, so a growing turn adds
// to its last row rather than adding rows.
func conciseSegments(calls []Call) [][]Call {
	return callSegments(calls, func(call *Call) bool { return !call.Terminal && !previewableOutput(*call) })
}

// conciseKind is what a call did, for a concise row's sum.
type conciseKind int

const (
	conciseRead conciseKind = iota
	conciseSearch
	conciseList
	conciseCommand
	conciseOther
)

// conciseKindOf sorts a call by the core tool it is, a command by its
// terminal icon too; any other tool sums under its own name.
func conciseKindOf(call *Call) conciseKind {
	switch {
	case call.Name == "read_file" || call.Name == "read_skill_resource":
		return conciseRead
	case call.Name == "search_files":
		return conciseSearch
	case call.Name == "list_directory":
		return conciseList
	case call.Name == "run_command" || call.Icon == "terminal":
		return conciseCommand
	}
	return conciseOther
}

// conciseTally is one part of a concise row's sum: a kind of work, and how
// much of it ran. Files and directories count once however often they
// were read; searches, commands and other calls count each time.
type conciseTally struct {
	kind  conciseKind
	call  *Call // borrowed from this frame for the tool's name
	count int
}

// conciseTallies sums run in the order each kind first ran. explore says
// the run only looked: it read, searched or listed and changed nothing.
func conciseTallies(run []Call) (tallies []conciseTally, explore bool) {
	explore = true
	// One-based positions preserve first-use order without formatting a key
	// per call. Reads and listings have distinct input namespaces.
	var positions [conciseOther]int
	type labelKey struct{ name, label, key string }
	others := make(map[labelKey]int)
	files, dirs := make(map[string]bool), make(map[string]bool)
	for i := range run {
		call := &run[i]
		kind := conciseKindOf(call)
		if kind == conciseCommand || kind == conciseOther {
			explore = false
		}
		if (kind == conciseRead || kind == conciseList) && call.Detail != "" {
			seen := files
			if kind == conciseList {
				seen = dirs
			}
			if seen[call.Detail] {
				continue
			}
			seen[call.Detail] = true
		}
		var pos int
		if kind == conciseOther {
			key := labelKey{call.Name, call.Label, call.LabelKey}
			pos = others[key]
			if pos == 0 {
				others[key] = len(tallies) + 1
			}
		} else {
			pos = positions[kind]
			if pos == 0 {
				positions[kind] = len(tallies) + 1
			}
		}
		if pos == 0 {
			tallies = append(tallies, conciseTally{kind: kind, call: call, count: 1})
		} else {
			tallies[pos-1].count++
		}
	}
	return tallies, explore
}

// conciseSummary is a run's row: what it did, active while any call runs,
// with its color following the last call in execution order.
func conciseSummary(c *ui.Context, run []Call) Call {
	tallies, explore := conciseTallies(run)
	head := Call{ID: run[0].ID, Icon: "settings-2", steady: true}
	for i := range run {
		if run[i].Running || run[i].AwaitingModel && awaitingModel(run[i]) {
			head.Running = true
			break
		}
	}
	last := run[len(run)-1]
	head.Failed, head.Warning, head.Pending = last.Failed, flagged(last), last.Pending
	// Between its calls a working run awaits the model: it stays running,
	// so its mark turns on until the run settles rather than blinking to
	// the tool's icon and back with each call.
	busy := head.Running
	switch {
	case explore && busy:
		head.Label = i18n.T(c, "tool_summary_exploring")
	case explore:
		head.Label = i18n.T(c, "tool_summary_explored")
	case busy:
		head.Label = i18n.T(c, "tool_summary_working")
	default:
		head.Label = i18n.T(c, "tool_summary_worked")
	}
	parts := make([]string, 0, len(tallies))
	for _, t := range tallies {
		switch t.kind {
		case conciseRead:
			parts = append(parts, i18n.T(c, "tool_summary_read", "count", t.count))
		case conciseSearch:
			parts = append(parts, i18n.T(c, "tool_summary_search", "count", t.count))
		case conciseList:
			parts = append(parts, i18n.T(c, "tool_summary_list", "count", t.count))
		case conciseCommand:
			parts = append(parts, i18n.T(c, "tool_summary_command", "count", t.count))
		default:
			label := t.call.Label
			if label == "" && t.call.LabelKey != "" {
				label = i18n.T(c, t.call.LabelKey)
			}
			if label == "" {
				label = t.call.Name
			}
			if t.count > 1 {
				label = i18n.T(c, "tool_summary_other", "label", label, "count", t.count)
			}
			parts = append(parts, label)
		}
	}
	head.Detail = strings.Join(parts, i18n.T(c, "tool_summary_separator"))
	return head
}

// metaMark follows a settled row's detail with what its output held: the
// results a search found, or the lines it read.
func metaMark(c *ui.Context, call Call, size float32, color func() st.Color) {
	var text string
	switch {
	case call.Hits > 0:
		text = i18n.T(c, "tool_meta_hits", "count", call.Hits)
	case call.Lines > 0:
		text = i18n.T(c, "tool_meta_lines", "count", call.Lines)
	default:
		return
	}
	ui.Text(text).Key("meta").Style(st.FontSize(size), st.SingleLine(true), st.Shrink(0), st.TextColor(color)).Style(rowGlide)
}

// flowEase settles motion gently: quick to start, long to come to rest.
var flowEase = ui.CubicBezier(0.22, 1, 0.36, 1)

// flowEaseInOut eases in as gently as it eases out, for content that opens
// room for itself: the room grows without the jolt of a fast start.
var flowEaseInOut = ui.CubicBezier(0.4, 0, 0.2, 1)

// blockEnter brings a reply's new block in: it rises 2 DIPs as it fades in.
// Only appearing animates, so a block growing as it streams stays put; a
// transcript opened from its history shows at once, as MyGo plays Enter
// only inside a parent the last frame showed.
var blockEnter = st.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 480 * time.Millisecond, Ease: flowEaseInOut}, Colors: true, Pose: true}), st.Enter(st.Translate(0, 2), st.Blur(2)))

// detailEnter brings a row's new detail in, as a tool's latest call
// replaces the one before: the old text goes at once, so the two never
// overlap, and the new one comes up where it was from a dim start rather
// than from nothing, so it never blinks out, and a sweep over it reads on.
var detailEnter = st.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: kit.EaseOut}, Colors: true, Position: true, Opacity: true}), st.Enter(st.Opacity(0.3)))

// glyphFade cross-fades a row's icon slot: the glyph going leaves a copy
// that fades where it was, taking no room, as the next fades in over it.
var glyphFade = st.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: flowEaseInOut}, Colors: true, Opacity: true}), st.Enter(st.Opacity(0)), st.Exit(st.Opacity(0)))

// rowGlide moves a part of a row to where its row now puts it, as the text
// before it grows or shrinks (a state's word, a count, a new detail), so it
// slides there rather than jumping.
var rowGlide = st.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: kit.EaseOut}, Position: true}))

// childAvatar is a subagent's avatar (kit.ChildAvatarState): colored while
// running, neutral gray when not running.
func childAvatar(c *ui.Context, k Child, size float32) {
	ui.Box().Key("child-avatar").Style(st.Size(size), st.Shrink(0)).Children(func() {
		kit.ChildAvatarState(c, k.ID, k.Avatar, size, !k.Unsynced && k.Status.Active())
	})
}

// childStack is the subagents' avatars side by side, each overlapping the
// one before by a third and ringed in the page's color.
func childStack(c *ui.Context, kids []Child, size float32, cache *turnCache) {
	const ring = 1.5
	d := rowIcon(size)
	cell := d + 2*ring
	ground := theme.Of(c).Background
	ui.Row().Key("child-stack").Style(st.Shrink(0), st.Align(st.Center)).Children(func() {
		for i, k := range kids {
			b := ui.Box().Key(cmp.Or(k.Turn, k.ID)).Style(st.Size(cell), st.Radius(cell/2), st.Background(ground), st.Align(st.Center), st.Justify(st.Center)).Style(st.Shrink(0))
			if i > 0 {
				b.Style(st.Margin(0, 0, 0, -cell/3))
			}
			b.Children(func() {
				avatar := ui.NewMemo(func() string { return cache.childIdentity(k).Avatar })
				ui.Dynamic(func() {
					current := k
					current.Avatar = avatar.Get()
					childAvatar(c, current, d)
				})
			})
		}
	})
}
