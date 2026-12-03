package shell

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// noticeAge writes a compact relative age (e.g. 1s, 5m, 1h, 2d) for the bell
// popover and the notification centre; the preview counts from its fixed time.
func (a *App) noticeAge(c *ui.Context, n *preview.Notice) string {
	now := c.Now()
	if a.Preview {
		now = preview.Now
	}
	return compactNoticeAge(n.Time, now)
}

func compactNoticeAge(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	d := now.Sub(at)
	if d < time.Second {
		return "1s"
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo", int(d/(30*24*time.Hour)))
	default:
		return fmt.Sprintf("%dy", int(d/(365*24*time.Hour)))
	}
}

// SortNotices orders notices newest first.
func SortNotices(list []*preview.Notice) []*preview.Notice {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b *preview.Notice) int { return b.Time.Compare(a.Time) })
	return out
}

// noticeLook is a kind's glyph, its color and label.
func noticeLook(p *theme.Palette, k preview.NoticeKind) (*ui.SVG, ui.Color, string) {
	switch k {
	case preview.NoticeCompleted:
		return icons.CircleCheck, p.Success, "activity_completed"
	case preview.NoticeFailed:
		return icons.CircleX, p.Danger, "activity_failed"
	case preview.NoticeApproval:
		return icons.ShieldAlert, p.Warning, "activity_approval"
	case preview.NoticeInput:
		return icons.Question, p.Warning, "activity_input"
	}
	return icons.Info, p.MutedForeground, "notifications"
}

// bell is the activity centre: a bell with a dot while notices are unread,
// opening a popover to its right with Mark all as read, Delete read and the
// notices, newest first.
func (a *App) bell(c *ui.Context) {
	p := theme.Of(c)
	unread := 0
	for _, n := range a.Data.Notices {
		if !n.Read {
			unread++
		}
	}
	label := i18n.T(c, "notifications")
	b := railChosen(c, kit.IconButton(c.Key("bell"), icons.Bell, label, RailButton, a.activity), a.activity).OnClick(func() { a.activity = !a.activity })
	b.HasPopup(ui.PopupDialog).Expanded(a.activity)
	if unread > 0 {
		b.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(ui.Rect{X: r.X + r.W - 12, Y: r.Y + 6, W: 6, H: 6}, p.Danger, 3)
		})
	}
	w, h := c.Size()
	panel := kit.Popover(c, b, &a.activity, func() {
		ui.Row(c.Key("head")).Height(40).PaddingStart(8).Gap(4).Children(func() {
			center := i18n.T(c, "notification_center")
			kit.Ghost(c.Key("center"), center, false).Height(28).PaddingX(4).Gap(4).Children(func() {
				ui.Text(c, center).FontSize(14).FontWeight(500)
				ui.Icon(c, icons.ChevronRight).FontSize(14).TextColor(p.MutedForeground)
			}).OnClick(func() {
				if a.Preview && !a.Demo() {
					kit.PreviewNotice(c)
				} else {
					a.activity = false
					a.Navigate(NotificationsPage)
				}
			})
			ui.Spacer(c)
			kit.IconButton(c.Key("read"), icons.CheckCheck, i18n.T(c, "notifications_read_all"), 28, false).
				Disabled(unread == 0).OnClick(func() {
				a.readNotices()
			})
			read := len(a.Data.Notices) - unread
			kit.IconButton(c.Key("delete"), icons.Trash, i18n.T(c, "notification_delete_read"), 28, false).
				Disabled(read == 0).OnClick(func() {
				a.dismissRead()
			})
		})
		ui.Scroll(c.Key("list")).MaxHeight(min(h-160, 360)).Gap(2).Children(func() {
			if len(a.Data.Notices) == 0 {
				kit.Result(c, kit.ResultProps{Icon: icons.Bell, Title: i18n.T(c, "notifications_empty")})
				return
			}
			for _, n := range SortNotices(a.Data.Notices) {
				a.noticeRow(c, n)
			}
		})
	})
	if panel != (ui.Element{}) {
		panel.AttachTo(b, ui.AnchorRight, ui.AnchorLeft).MarginStart(8).Width(min(360, w-32)).Gap(4)
	}
}

// noticeRow is a row padded 8 on every side: the kind's glyph, the title (medium while
// unread) followed by a muted one-line description, the compact age and the
// unread dot. A click reads it and opens what it is about.
func (a *App) noticeRow(c *ui.Context, n *preview.Notice) {
	p := theme.Of(c)
	title := noticeTitle(c, n)
	summary := strings.Join(strings.Fields(n.Message), " ")
	glyph, color, kind := noticeLook(p, n.Kind)
	age := a.noticeAge(c, n)
	row := ui.ButtonBase(c.Key(n.ID)).Padding(8).Gap(8).Radius(p.Radius).Cursor(ui.CursorPointer).
		Label(title + " · " + a.hostName(c, n.Host) + " · " + i18n.T(c, kind) + " · " + n.Message)
	text := p.PopoverForeground
	if n.Read {
		text = p.MutedForeground
	}
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.TextColor(text).Children(func() {
		ui.Icon(c, glyph).FontSize(16).TextColor(color).Shrink(0)
		ui.Row(c.Key("content")).Grow(1).Shrink(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			t := ui.Text(c.Key("title"), title).FontSize(14).SingleLine().Ellipsis("…")
			if !n.Read {
				t.FontWeight(500)
			}
			if summary != "" {
				t.Shrink(0).MaxWidth(120)
				ui.Text(c.Key("desc"), summary).FontSize(14).SingleLine().Ellipsis("…").TextColor(p.MutedForeground).Grow(1).Shrink(1).MinWidth(0)
			} else {
				t.Grow(1).Shrink(1).MinWidth(0)
			}
		})
		ui.Text(c.Key("age"), age).FontSize(12).FontFeatures("tnum").SingleLine().TextColor(p.MutedForeground).Shrink(0)
		// The dot's room stays when read, so the ages line up.
		dot := ui.Box(c).Size(6, 6).Radius(3).Shrink(0)
		if !n.Read {
			dot.Background(p.Primary)
		}
	}).OnClick(func() {
		a.readNotice(n)
		a.activity = false
		switch {
		case n.Target != nil && a.OpenNoticeTarget(c, n):
		case n.Link != "":
			a.openKnowledge(c, n.Node, n.Link)
		case n.Session != "":
			a.OpenConversationOn(n.Node, n.Session)
		}
	})
}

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
func (l lane) look(p *theme.Palette) (tone kit.Tone, glyph *ui.SVG, color ui.Color) {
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
func (a *App) strip(c *ui.Context, plan stripPlan) {
	if len(plan.lanes) == 0 {
		return
	}
	slots, groups, lanes := plan.slots, plan.groups, plan.lanes
	ui.Row(c.Key("strip")).Gap(laneGap).Shrink(0).Children(func() {
		for _, l := range lanes {
			list := groups[l]
			ui.Row(c.Key(int(l))).Gap(stripGap).Shrink(0).Children(func() {
				shown := list
				if len(list) > slots {
					shown = list[:slots-1]
				}
				for _, cv := range shown {
					a.avatar(c, cv, l)
				}
				if rest := len(list) - len(shown); rest > 0 {
					a.overflow(c, l, list, rest)
				}
			})
		}
	})
}

// stripPlan is what the strip shows in the room it shares with the title:
// its groups, the lanes that fit and the buttons each shows, and its width.
type stripPlan struct {
	groups map[lane][]*preview.Conversation
	lanes  []lane
	slots  int
	width  float32
}

// planStrip fits the strip into room, which the title, or the band's tabs
// in its place, shares with it.
func (a *App) planStrip(c *ui.Context, room float32) stripPlan {
	groups := map[lane][]*preview.Conversation{}
	add := func(list []*preview.Conversation) {
		for _, cv := range list {
			switch {
			case cv.Archived:
			case cv.Status == preview.Waiting:
				groups[laneWaiting] = append(groups[laneWaiting], cv)
			case cv.Status == preview.Running:
				groups[laneRunning] = append(groups[laneRunning], cv)
			case cv.Status == preview.Unread:
				groups[laneCompleted] = append(groups[laneCompleted], cv)
			}
		}
	}
	source := a.Sidebar.Data
	if source == nil {
		source = a.Data
	}
	for _, pr := range source.Projects {
		add(pr.Conversations)
	}
	// Chats without a project show too, their preview naming none.
	add(source.Unassigned)
	w, _ := c.Size()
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
func (a *App) avatar(c *ui.Context, cv *preview.Conversation, l lane) {
	p := theme.Of(c)
	title := sidebar.Title(c, cv)
	b := ui.ButtonBase(c.Key(sidebar.RowKey(cv))).Label(title+" · "+i18n.T(c, l.key())).Size(28, 28).Radius(p.Radius).Center().Shrink(0).Cursor(ui.CursorPointer)
	b.Children(func() {
		tone, _, color := l.look(p)
		if l == laneRunning {
			kit.Agent(c, cv.ID, kit.AgentColor(c, cv.ID), true, 20)
			return
		}
		ui.Box(c).Size(20, 20).Shrink(0).Children(func() {
			kit.Agent(c, cv.ID, color, false, 20)
			kit.StatusRing(c, tone, p.Background).Absolute().Right(0).Bottom(0)
		})
	}).OnClick(func() { a.OpenConversation(cv.ID) })
	a.preview(c, b, cv)
}

// overflow is a group's +N: a 28 DIP text button in the lane's color
// (12 DIP), its name as the tooltip, opening a 300 DIP popover below it
// that lists the group's sessions as 36 DIP rows.
func (a *App) overflow(c *ui.Context, l lane, list []*preview.Conversation, rest int) {
	p := theme.Of(c)
	_, _, color := l.look(p)
	if l == laneRunning {
		color = p.Foreground.Alpha(0.9)
	}
	name := i18n.T(c, l.key())
	holder := ui.Box(c.Key("more")).Size(28, 28).Shrink(0)
	open := ui.Local(holder, "open", func() bool { return false })
	holder.Children(func() {
		b := ui.ButtonBase(c.Key("button")).Label(fmt.Sprintf("%s · +%d", name, rest)).Size(28, 28).
			Radius(p.Radius).Center().Cursor(ui.CursorPointer).OnClick(func() { *open = !*open })
		b.HasPopup(ui.PopupDialog).Expanded(*open)
		kit.Tooltip(c, b, name)
		b.Children(func() {
			ui.Textf(c, "+%d", rest).FontSize(12).TextColor(color)
		})
		_, h := c.Size()
		panel := kit.Popover(c, b, open, func() {
			ui.Scroll(c.Key("list")).MaxHeight(min(320, h-96)).Gap(4).Children(func() {
				for _, cv := range list {
					a.overflowRow(c, cv, l, open)
				}
			})
		})
		if panel != (ui.Element{}) {
			panel.AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(4, 0, 0, 0).Width(300)
		}
	})
}

// overflowRow is a session in a +N popover: a ghost row with its 16 DIP
// agent mark, its title and the lane's 16 DIP progress glyph.
func (a *App) overflowRow(c *ui.Context, cv *preview.Conversation, l lane, open *bool) {
	p := theme.Of(c)
	_, glyph, color := l.look(p)
	title := sidebar.Title(c, cv)
	row := kit.Ghost(c.Key(sidebar.RowKey(cv)), title+" · "+i18n.T(c, l.key()), false).Height(36).PaddingX(8).Gap(8).Shrink(0).Justify(ui.Start)
	row.Children(func() {
		kit.Agent(c, cv.ID, kit.AgentColor(c, cv.ID), false, 16)
		ui.Text(c, title).FontSize(14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ui.Icon(c, glyph).FontSize(16).TextColor(color).Shrink(0)
	}).OnClick(func() {
		*open = false
		a.OpenConversation(cv.ID)
	})
	a.preview(c, row, cv)
}

// preview shows a session's hover card: its title over its project, right-
// aligned with anchor 40 DIPs under its top edge (Anchor::TopRight, top_10),
// clearing the 28 DIP avatar.
func (a *App) preview(c *ui.Context, anchor ui.Element, cv *preview.Conversation) {
	project := i18n.T(c, "activity_no_project")
	if pr := a.Data.ProjectHolding(cv); pr != nil {
		project = pr.Name
	}
	kit.SessionCard(c, anchor, kit.Session{Title: sidebar.Title(c, cv), Project: project}, false, kit.Bottom, func(card ui.Element) {
		card.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(12, 0, 0, 0)
	})
}
