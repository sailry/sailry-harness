package shell

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// lane is the group a session shows in on the header's strip.
type lane int

const (
	laneWaiting lane = iota
	laneRunning
	laneCompleted
)

// key is the lane's name: its tooltip and its status.
func (l lane) key() string {
	return [...]string{"activity_waiting", "activity_running", "activity_completed"}[l]
}

// look is the lane's status tone and its color, and the progress glyph that
// marks it in lists.
func (l lane) look(p *theme.Palette) (tone kit.Tone, glyph *ui.SVG, color style.Color) {
	switch l {
	case laneWaiting:
		return kit.Caution, icons.ProgressWaiting, p.Warning
	case laneCompleted:
		return kit.Positive, icons.ProgressCompleted, p.Success
	}
	return kit.Info, icons.ProgressRunning, p.Primary
}

// The strip's metrics: 28 DIP buttons 4 apart in groups 12 apart.
const (
	stripButton = 28
	stripGap    = 4
	laneGap     = 12
)

// stripWidth is the strip's width with groups of the given sizes showing up
// to slots buttons each, a +N among them.
func stripWidth(sizes []int, slots int) float32 {
	w := float32(0)
	for i, n := range sizes {
		n = min(n, slots)
		w += float32(n*stripButton + (n-1)*stripGap)
		if i > 0 {
			w += laneGap
		}
	}
	return w
}

// strip is the header's activity strip, the session status at the end of the
// main region's title room: the sessions waiting, running and finished
// unread, in that order, as groups 12 DIPs apart of 28 DIP buttons 4 apart.
// A group shows up to three (two under 480 DIPs), or one fewer and +N
// opening the rest, as planStrip fits them into the room the strip shares
// with the title, which keeps titleRoom of it: in less, the groups show
// fewer, down to a group's +N alone. The pointer resting on one shows its
// title and project.
func (a *App) strip(c *ui.Context, plan func() stripPlan) {
	lanes := ui.NewMemoFunc(func() []lane { return plan().lanes }, slices.Equal[[]lane])
	ui.Show(func() bool { return len(lanes.Get()) != 0 }, func() {
		ui.Row().Key("strip").Style(style.Gap(laneGap), style.Shrink(0)).Children(func() {
			ui.For(lanes.Get, func(l lane) lane { return l }, func(l lane) {
				list := ui.NewMemoFunc(func() []activityItem { return plan().groups[l] }, slices.Equal[[]activityItem])
				shown := ui.NewMemoFunc(func() []activityItem {
					items, slots := list.Get(), plan().slots
					if slots > 0 && len(items) > slots {
						return items[:slots-1]
					}
					return items
				}, slices.Equal[[]activityItem])
				rest := ui.NewMemo(func() int { return len(list.Get()) - len(shown.Get()) })
				ui.Row().Key(int(l)).Style(style.Gap(stripGap), style.Shrink(0)).Children(func() {
					ui.For(shown.Get, activityItem.key, func(item activityItem) { ui.Dynamic(func() { a.avatar(c, item, l) }) })
					ui.Show(func() bool { return rest.Get() > 0 }, func() {
						ui.Dynamic(func() { a.overflow(c, l, list.Get, rest.Get) })
					})
				})
			})
		})
	})
}

// Never retain a transcript graph in an activity button. Its source Node
// and session identify both the row and the action across snapshots.
type activityItem struct {
	node, id, title, project string
}

func (i activityItem) key() [2]string { return [2]string{i.node, i.id} }

func sameStrip(x, y stripPlan) bool {
	if x.slots != y.slots || !slices.Equal(x.lanes, y.lanes) {
		return false
	}
	for _, l := range x.lanes {
		if !slices.Equal(x.groups[l], y.groups[l]) {
			return false
		}
	}
	return true
}

// stripPlan is what the strip shows in the room it shares with the title:
// its groups, the lanes that fit and the buttons each shows, and its width.
type stripPlan struct {
	groups map[lane][]activityItem
	lanes  []lane
	slots  int
	width  float32
}

// planStrip fits the strip into room, which the title, or the band's tabs
// in its place, shares with it.
func (a *App) planStrip(c *ui.Context, room float32) stripPlan {
	groups := map[lane][]activityItem{}
	add := func(list []*preview.Conversation, project string) {
		for _, cv := range list {
			var l lane
			switch {
			case cv.Archived:
				continue
			case cv.Status == preview.Waiting:
				l = laneWaiting
			case cv.Status == preview.Running:
				l = laneRunning
			case cv.Status.IsUnread():
				l = laneCompleted
			default:
				continue
			}
			item := activityItem{node: cv.Node, id: cv.ID, title: sidebar.Title(c, cv), project: project}
			groups[l] = append(groups[l], item)
		}
	}
	source := a.Sidebar.Data
	if source == nil {
		source = a.Data
	}
	for _, pr := range source.Projects {
		add(pr.Conversations, pr.Name)
	}
	// Chats without a project show too, their preview naming none.
	add(source.Unassigned, i18n.T(c, "activity_no_project"))
	w := c.Size().Get().Width
	slots := 3
	if w < 480 {
		// Keep the header's tools reachable in a narrow window.
		slots = 2
	}
	if len(groups) == 0 {
		// An empty strip would still take one of the header's gaps, leaving
		// the buttons on either side of it twice as far apart.
		return stripPlan{}
	}
	var lanes []lane
	var sizes []int
	for _, l := range []lane{laneWaiting, laneRunning, laneCompleted} {
		if n := len(groups[l]); n > 0 {
			lanes, sizes = append(lanes, l), append(sizes, n)
		}
	}
	// The room is the title's, a spacer's and the strip's, one gap between
	// them. The title shortens first; then the groups fold, the strip never
	// reaching into the title's room.
	free := room - 2*ButtonGap
	for slots > 1 && stripWidth(sizes, slots) > free-titleRoom {
		slots--
	}
	// Without the room for every group's one button beside a title
	// shortened to nothing, the last groups leave rather than cover the
	// page's actions: the sessions needing attention stay longest.
	for len(sizes) > 0 && stripWidth(sizes, slots) > free {
		lanes, sizes = lanes[:len(lanes)-1], sizes[:len(sizes)-1]
	}
	if len(lanes) == 0 {
		return stripPlan{}
	}
	return stripPlan{groups: groups, lanes: lanes, slots: slots, width: stripWidth(sizes, slots)}
}

// avatar is a session's 28 DIP text button (Kit's text variant: no fill,
// no selected state) holding its 20 DIP agent mark: turning in its color
// while it runs, otherwise in the lane's color with the lane's status dot
// in a 1 DIP background ring at its bottom right.
func (a *App) avatar(c *ui.Context, item activityItem, l lane) {
	p := theme.Of(c)
	title := item.title
	b := ui.ButtonBase().Key(item.key()).Label(title+" · "+i18n.T(c, l.key())).Style(style.Size(28), style.Radius(p.Radius), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0), style.Cursor(style.CursorPointer))
	b.Children(func() {
		tone, _, color := l.look(p)
		if l == laneRunning {
			kit.Agent(c, item.id, kit.AgentColor(c, item.id), true, 20)
			return
		}
		ui.Box().Style(style.Size(20), style.Shrink(0)).Children(func() {
			kit.Agent(c, item.id, color, false, 20)
			kit.StatusRing(c, tone, p.Background).Style(style.Position(style.Absolute), style.Right(0), style.Bottom(0))
		})
	}).OnClick(func() { a.OpenConversationOn(item.node, item.id) })
	item.preview(c, b)
}

// overflow is a group's +N: a 28 DIP text button in the lane's color
// (12 DIP), its name as the tooltip, opening a 300 DIP popover below it
// that lists the group's sessions as 36 DIP rows.
func (a *App) overflow(c *ui.Context, l lane, list func() []activityItem, rest func() int) {
	p := theme.Of(c)
	_, _, color := l.look(p)
	if l == laneRunning {
		color = p.Foreground.Alpha(0.9)
	}
	name := i18n.T(c, l.key())
	open := ui.NewSignal(false)
	size := c.Size()
	ui.Box().Key("more").Style(style.Size(28), style.Shrink(0)).Children(func() {
		b := ui.ButtonBase().Key("button").Label(func() string { return fmt.Sprintf("%s · +%d", name, rest()) }).Style(style.Size(28), style.Radius(p.Radius), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).OnClick(func() { open.Set(!open.Peek()) })
		b.HasPopup(ui.PopupDialog).Expanded(open)
		kit.Tooltip(c, b, name)
		b.Children(func() {
			ui.Text(func() string { return fmt.Sprintf("+%d", rest()) }).Style(style.FontSize(kit.CaptionFont), style.TextColor(color))
		})
		kit.Popover(c, b, open, func(panel ui.Element) {
			panel.Style(style.Width(300))
			ui.ScrollView().Key("list").Style(style.MaxHeight(func() float32 { return min(320, size.Get().Height-96) }), style.Gap(4)).Children(func() {
				ui.For(list, activityItem.key, func(item activityItem) {
					ui.Dynamic(func() { a.overflowRow(c, item, l, open) })
				})
			})
		}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 4})
	})
}

// overflowRow is a session in a +N popover: a ghost row with its 16 DIP
// agent mark, its title and the lane's 16 DIP progress glyph.
func (a *App) overflowRow(c *ui.Context, item activityItem, l lane, open *ui.Signal[bool]) {
	p := theme.Of(c)
	_, glyph, color := l.look(p)
	title := item.title
	row := kit.Ghost(c, title+" · "+i18n.T(c, l.key()), false).Key(item.key()).Style(style.Height(36), style.PaddingX(8), style.Gap(8), style.Shrink(0), style.Justify(style.Start))
	row.Children(func() {
		kit.Agent(c, item.id, kit.AgentColor(c, item.id), false, 16)
		ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		ui.Icon(glyph).Style(style.FontSize(16), style.TextColor(color), style.Shrink(0))
	}).OnClick(func() {
		open.Set(false)
		a.OpenConversationOn(item.node, item.id)
	})
	item.preview(c, row)
}

// preview shows a session's hover card: its title over its project, right-
// aligned with anchor 40 DIPs under its top edge (Anchor::TopRight, top_10),
// clearing the 28 DIP avatar.
func (item activityItem) preview(c *ui.Context, anchor ui.Element) {
	kit.SessionCard(c, anchor, kit.Session{Title: item.title, Project: item.project}, false, kit.Bottom, nil)
}
