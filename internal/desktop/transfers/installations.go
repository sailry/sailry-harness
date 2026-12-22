package transfers

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Button mounts the rail trigger and its anchored queue. The caller owns
// visibility and open, and notifies queue after changing entries in place.
func Button(c *ui.Context, queue *ui.Signal[*Queue], open *ui.Signal[bool], retry func(Entry)) {
	label := func() string { return i18n.T(c, "installation_title") }
	b := kit.GhostLook(c, ui.ButtonBase().Key("installations").Label(label), false).Style(s.Size(36), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		fill := p.Active
		if p.Dark && p.Variant == nil {
			fill = p.SelectionAccent()
		}
		return s.When(open.Get(), s.Background(fill), s.Hover(s.Background(fill)))
	}))
	kit.Tooltip(c, b, label(), kit.TooltipProps{Placement: kit.Right})
	b.OnClick(func() { open.Set(!open.Peek()) }).HasPopup(ui.PopupDialog).Expanded(open)
	b.Children(func() {
		active := ui.NewMemo(func() bool { return slices.ContainsFunc(queue.Get().Entries, Entry.Active) })
		ui.Row().Key("mark").Style(s.Size(20), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(active, func() { ring(c, queue) })
			ui.Icon(icons.Download).Style(s.FontSize(16), s.When(active.Get, s.FontSize(12)))
		})
		ui.Show(func() bool { return slices.ContainsFunc(queue.Get().Entries, Entry.Terminal) }, func() {
			ui.Box().Key("attention").IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(6), s.Right(6), s.Size(6), s.Radius(3), s.Background(func() s.Color { return theme.Of(c).Danger }))
		})
	})
	size := c.Size()
	kit.Popover(c, b, open, func(panel ui.Element) {
		panel.Style(s.Padding(8), s.Width(func() float32 { return min(332, size.Get().Width-76) }))
		count := ui.NewMemo(func() string { return strconv.Itoa(len(queue.Get().Entries)) })
		ui.Row().Key("heading").Style(s.Height(32), s.PaddingX(8), s.Gap(6), s.Align(s.Center), s.Shrink(0)).Label(func() string { return label() + " " + count.Get() }).Children(func() {
			ui.Text(label).Style(s.FontSize(kit.RowFont))
			ui.Dynamic(func() { kit.Tag(c, count.Get()) })
		})
		ui.Show(func() bool { return Visible(queue.Get()) }, func() {
			ui.Box().Style(s.Height(1), s.Shrink(0), s.Margin(4, 8), s.Background(func() s.Color { return theme.Of(c).Separator() }))
			ui.ScrollView().Key("list").Style(s.MaxHeight(func() float32 { return min(size.Get().Height*.65, 340) }), s.Gap(2)).Children(func() {
				ui.For(func() []Entry { return queue.Get().Entries }, func(e Entry) string { return e.Key }, func(e Entry) {
					row(c, e, queue, retry)
				})
			})
		}, func() {
			kit.Result(c, kit.ResultProps{Icon: icons.Download, Title: i18n.T(c, "installation_empty")})
		})
	}, ui.Placement{Side: ui.SideRight, Offset: 8})
}

func row(c *ui.Context, e Entry, queue *ui.Signal[*Queue], retry func(Entry)) {
	status, detail, label := entryLabels(c, e)
	item := ui.Row().Key(e.Key).Style(s.MinHeight(36), s.PaddingX(8), s.Gap(10), s.Align(s.Center), s.Radius(func() float32 { return theme.Of(c).Radius })).Label(detail)
	hover := ui.NewSignal(false)
	reveal := func() bool { return e.Actionable && (hover.Get() || item.FocusWithin()) }
	item.OnHover(hover.Set).Style(s.Dynamic(func() s.Attr { return s.When(reveal(), s.Background(theme.Of(c).Hover)) }))
	item.Children(func() {
		if e.Active() && e.Connected {
			v, measured := e.Measured()
			kit.RingSized(c, 16, 2, v, !measured, kit.Info, status)
		} else {
			icon := icons.Clock
			tone := func() s.Color { return theme.Of(c).MutedForeground }
			switch e.Status {
			case Failed:
				icon, tone = icons.CircleAlert, func() s.Color { return theme.Of(c).Danger }
			case Uncertain:
				icon, tone = icons.CircleQuestion, func() s.Color { return theme.Of(c).Warning }
			}
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(tone), s.Shrink(0))
		}
		title := ui.Text(e.Title).Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		kit.Tooltip(c, title, detail)
		ui.Row().Key("meta").Style(s.MinWidth(58), s.MaxWidth(s.Percent(52)), s.Justify(s.End), s.Invisible(reveal)).Children(func() {
			ui.Text(label).Style(s.FontSize(kit.RowFont), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.Shrink(1))
		})
		if !e.Actionable {
			return
		}
		ui.Row().Key("actions").Style(s.Position(s.Absolute), s.Right(2), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Gap(2), s.Invisible(func() bool { return !reveal() })).Children(func() {
			ui.Show(func() bool { return e.Retryable && (queue.Get().RetryAction != nil || retry != nil) }, func() {
				kit.Action(c, icons.Redo, i18n.T(c, "installation_retry"), false).Key("retry").OnClick(func() {
					q := queue.Peek()
					if q.RetryAction != nil {
						q.RetryAction(e)
					} else {
						q.Retry(e.Key)
						retry(e)
					}
					queue.Notify()
				})
			})
			kit.Action(c, icons.Close, i18n.T(c, "installation_remove"), false).Key("remove").OnClick(func() {
				q := queue.Peek()
				entry := e
				entry.Retryable = e.Retryable && (q.RetryAction != nil || retry != nil)
				if q.Dismiss != nil {
					q.Dismiss(entry)
				} else {
					q.Remove(e.Key)
				}
				queue.Notify()
			})
		})
	})
}

// The rail uses the theme's progress token and a thinner stroke than the row.
func ring(c *ui.Context, queue *ui.Signal[*Queue]) {
	box := ui.Box().Key("ring").IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
	type progress struct {
		color    s.Color
		value    float64
		measured bool
		fps      float32
	}
	var current progress
	ui.Watch(func() progress {
		value, measured := Overall(queue.Get().Entries)
		return progress{theme.Of(c).Progress, value, measured, kit.ActivityFrameRate(c)}
	}, func(p, _ progress) {
		current = p
		box.Repaint()
	})
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		color, value, measured, fps := current.color, current.value, current.measured, current.fps
		const width = 1.5
		path := circle(r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-width)/2)
		pt.StrokePath(path, width, color.Alpha(.25))
		from, to := float32(0), float32(min(max(value/100, 0), 1))
		if !measured {
			if fps > 0 {
				pt.AnimationFrameRate(fps)
				from = float32(pt.Now().UnixMilli()%1000) / 1000 * .75
			}
			to = from + .25
		}
		if to > from {
			pt.StrokePath(path.Trim(from, to), width, color)
		}
	})
}
