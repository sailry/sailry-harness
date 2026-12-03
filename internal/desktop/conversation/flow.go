package conversation

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// replyingRing circles an avatar of size while its speaker replies: 2 DIPs
// out from its edge, outside its box, so nothing around it moves.
func replyingRing(c *ui.Context, size float32) {
	kit.ReplyingRing(c, size, nil)
}

// runningMark stands in a running row for its icon: a small turning ring.
func runningMark(c *ui.Context, size float32) ui.Element {
	box := ui.Box(c.Key("running")).Size(rowIcon(size), rowIcon(size)).Shrink(0).Center()
	box.Children(func() { kit.SpectrumRing(c, "ring", rowIcon(size)-3, 1.5, 900*time.Millisecond, false) })
	return box
}

// failedMark follows a failed row's text: a cross in a tinted disc, so the
// row's outcome reads without words.
func failedMark(c *ui.Context, size float32) {
	p := theme.Of(c)
	d := rowIcon(size)
	ui.Box(c.Key("failed")).Size(d, d).Radius(d / 2).Shrink(0).Background(p.Danger.Alpha(0.16)).Transition(rowGlide).Center().Children(func() {
		ui.Icon(c, icons.Close).FontSize(d * 0.62).TextColor(p.Danger)
	})
}

// countMark follows a tool's row that stands for n calls of it.
func countMark(c *ui.Context, size float32, n int) {
	p := theme.Of(c)
	// A count ticks in place, as a counter does.
	ui.Text(c.Key("count"), fmt.Sprintf("×%d", n)).FontSize(size).SingleLine().Shrink(0).TextColor(p.Description()).Transition(rowGlide)
}

// linkedRows lays out a run of tool rows, each after the first joined to
// the one above by a short line between their icons, and each new row
// entering below the others.
func (s *State) linkedRows(c *ui.Context, n int, key func(int) string, render func(int)) {
	ui.Column(c).Gap(railGap).Children(func() {
		for i := 0; i < n; i++ {
			ui.Column(c.Key("link-" + key(i))).Shrink(0).Transition(toolRowEnter).Children(func() {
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
	ui.Box(c.Key("connector")).Absolute().Left(railMargin(size)).Top(-(railGap + inset) + 2).
		Width(1).Height(railGap + 2*inset - 4).Background(theme.Of(c).Foreground.Alpha(0.14)).PassThrough()
}

// conciseTools draws calls for concise display (State.CompactDisplay): each
// run of consecutive calls, whatever their tools, is one row that sums up
// its work ("Explored: read 5 files, searched 3 times"); a terminal call (a
// question, a plan review) keeps a row of its own. No row opens, and
// nothing nests.
func (s *State) conciseTools(c *ui.Context, calls []Call) {
	runs := conciseSegments(calls)
	s.linkedRows(c, len(runs), func(i int) string { return runs[i][0].ID }, func(i int) {
		run := runs[i]
		if len(run) == 1 && run[0].Terminal {
			head := run[0]
			head.wrap = false
			head.Output, head.Load, head.BackgroundDetail = nil, nil, nil
			plain(c, "concise-"+head.ID, head)
			return
		}
		plain(c, "concise-"+run[0].ID, conciseSummary(c, run))
	})
}

// detailedSegments splits calls for detailed display: consecutive groupable,
// non-pending calls share one expandable summary row, while terminal,
// standalone, and pending-approval calls keep rows of their own.
func detailedSegments(calls []Call) [][]Call {
	var runs [][]Call
	for _, call := range calls {
		canGroup := groupable(call) && !call.Pending
		if n := len(runs); n > 0 && canGroup {
			prev := runs[n-1][0]
			if groupable(prev) && !prev.Pending {
				runs[n-1] = append(runs[n-1], call)
				continue
			}
		}
		runs = append(runs, []Call{call})
	}
	return runs
}

// conciseSegments splits calls into runs of consecutive calls, a terminal
// call standing alone. A run keeps its first call, so a growing turn adds
// to its last row rather than adding rows.
func conciseSegments(calls []Call) [][]Call {
	var runs [][]Call
	for _, call := range calls {
		if n := len(runs); n > 0 && !call.Terminal && !runs[n-1][0].Terminal {
			runs[n-1] = append(runs[n-1], call)
			continue
		}
		runs = append(runs, []Call{call})
	}
	return runs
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
func conciseKindOf(call Call) conciseKind {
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
	call  Call // the first call of an other tool, for its name
	count int
}

// conciseTallies sums run in the order each kind first ran. explore says
// the run only looked: it read, searched or listed and changed nothing.
func conciseTallies(run []Call) (tallies []conciseTally, explore bool) {
	explore = true
	at := map[string]int{}
	seen := map[string]bool{}
	for _, call := range run {
		kind := conciseKindOf(call)
		key := fmt.Sprint(kind)
		if kind == conciseOther {
			key = strings.Join([]string{call.Name, call.Label, call.LabelKey}, "\x00")
		}
		if kind == conciseCommand || kind == conciseOther {
			explore = false
		}
		i, ok := at[key]
		if !ok {
			i = len(tallies)
			at[key] = i
			tallies = append(tallies, conciseTally{kind: kind, call: call})
		}
		if kind == conciseRead || kind == conciseList {
			if call.Detail != "" {
				if input := key + "\x00" + call.Detail; seen[input] {
					continue
				} else {
					seen[input] = true
				}
			}
			tallies[i].count++
			continue
		}
		tallies[i].count++
	}
	return tallies, explore
}

// conciseSummary is a run's row: what it did, running while any call runs,
// failed or flagged when any is.
func conciseSummary(c *ui.Context, run []Call) Call {
	tallies, explore := conciseTallies(run)
	head := Call{ID: run[0].ID, Icon: "settings-2", steady: true}
	for _, call := range run {
		head.Running = head.Running || call.Running
		head.AwaitingModel = head.AwaitingModel || awaitingModel(call)
		head.Failed = head.Failed || call.Failed
		head.Warning = head.Warning || flagged(call)
		head.Pending = head.Pending || call.Pending
	}
	// Between its calls a working run awaits the model: it stays running,
	// so its mark turns on until the run settles rather than blinking to
	// the tool's icon and back with each call.
	busy := head.Running || head.AwaitingModel
	head.Running, head.AwaitingModel = busy, false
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
func metaMark(c *ui.Context, call Call, size float32) {
	var text string
	switch {
	case call.Hits > 0:
		text = i18n.T(c, "tool_meta_hits", "count", call.Hits)
	case call.Lines > 0:
		text = i18n.T(c, "tool_meta_lines", "count", call.Lines)
	default:
		return
	}
	ui.Text(c.Key("meta"), text).FontSize(size).SingleLine().Shrink(0).TextColor(theme.Of(c).Description()).Transition(rowGlide)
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
var blockEnter = ui.ElementTransition{Duration: 480 * time.Millisecond, Ease: flowEaseInOut, Colors: true, Enter: &ui.Motion{Y: 2, Blur: 2}}

// detailEnter brings a row's new detail in, as a tool's latest call
// replaces the one before: the old text goes at once, so the two never
// overlap, and the new one comes up where it was from a dim start rather
// than from nothing, so it never blinks out, and a sweep over it reads on.
var detailEnter = ui.ElementTransition{Duration: 240 * time.Millisecond, Ease: kit.EaseOut, Colors: true, Position: true, Enter: &ui.Motion{Opacity: 0.3}}

// glyphFade cross-fades a row's icon slot: the glyph going leaves a copy
// that fades where it was, taking no room, as the next fades in over it.
var glyphFade = ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: flowEaseInOut, Colors: true,
	Enter: &ui.Motion{}, Exit: &ui.Motion{}}

// rowGlide moves a part of a row to where its row now puts it, as the text
// before it grows or shrinks (a state's word, a count, a new detail), so it
// slides there rather than jumping.
var rowGlide = ui.ElementTransition{Duration: 240 * time.Millisecond, Ease: kit.EaseOut, Position: true}

// childAvatar is a subagent's avatar (kit.ChildAvatar). Its title's sweep says it runs.
func childAvatar(c *ui.Context, k Child, size float32) {
	ui.Box(c.Key("child-avatar")).Size(size, size).Shrink(0).Children(func() {
		kit.ChildAvatar(c, k.ID, k.Avatar, size)
	})
}

// childStack is the subagents' avatars side by side, each overlapping the
// one before by a third and ringed in the page's color.
func childStack(c *ui.Context, kids []Child, size float32) {
	const ring = 1.5
	d := rowIcon(size)
	cell := d + 2*ring
	ground := theme.Of(c).Background
	ui.Row(c.Key("child-stack")).Shrink(0).AlignItems(ui.Center).Children(func() {
		for i, k := range kids {
			b := ui.Box(c.Key(cmp.Or(k.Turn, k.ID))).Size(cell, cell).Radius(cell / 2).Background(ground).Center().Shrink(0)
			if i > 0 {
				b.Margin(0, 0, 0, -cell/3)
			}
			b.Children(func() { childAvatar(c, k, d) })
		}
	})
}
