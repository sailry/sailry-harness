package transfers

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Visible reports whether the rail shows the button: while there are
// requests (installations::visible).
func Visible(q *Queue) bool { return q != nil && len(q.Entries) > 0 }

// Button is the rail's installations button: a 36 DIP ghost button with the
// download arrow, smaller inside a progress ring while requests run, with a
// danger dot while one ended without success; it opens the requests in a
// compact popover to its right. retry runs again a retried request's work
// (preview_notice in the preview); without it and the queue's RetryAction
// nothing can retry, and no row offers Retry.
func Button(c *ui.Context, q *Queue, open *bool, retry func(e Entry)) {
	p := theme.Of(c)
	label := i18n.T(c, "installation_title")
	active, attention := false, false
	for _, e := range q.Entries {
		active = active || e.Active()
		attention = attention || e.Terminal()
	}
	b := kit.GhostLook(c, ui.ButtonBase(c.Key("installations")).Label(label), *open).Size(36, 36)
	kit.Tooltip(c, b, label, kit.TooltipProps{Placement: kit.Right})
	b.OnClick(func() { *open = !*open })
	b.HasPopup(ui.PopupDialog).Expanded(*open)
	b.Children(func() {
		ui.Row(c.Key("mark")).Size(20, 20).Center().Children(func() {
			size := float32(16)
			if active {
				size = 12
				value, measured := Overall(q.Entries)
				ring(c, p.Progress, value/100, !measured)
			}
			ui.Icon(c, icons.Download).FontSize(size)
		})
	})
	if attention {
		b.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(ui.Rect{X: r.X + r.W - 12, Y: r.Y + 6, W: 6, H: 6}, p.Danger, 3)
		})
	}
	w, h := c.Size()
	panel := kit.Popover(c, b, open, func() {
		count := strconv.Itoa(len(q.Entries))
		ui.Row(c.Key("heading")).Height(32).PaddingX(8).Gap(6).AlignItems(ui.Center).Shrink(0).Label(label + " " + count).Children(func() {
			ui.Text(c, label).FontSize(kit.RowFont)
			kit.Tag(c, count)
		})
		if len(q.Entries) == 0 {
			kit.Result(c, kit.ResultProps{Icon: icons.Download, Title: i18n.T(c, "installation_empty")})
			return
		}
		ui.Box(c).Height(1).Shrink(0).Margin(4, 8).Background(p.Separator())
		ui.Scroll(c.Key("list")).MaxHeight(min(h*0.65, 340)).Gap(2).Children(func() {
			for _, e := range q.Entries {
				e.Retryable = e.Retryable && (q.RetryAction != nil || retry != nil)
				row(c, e, func() {
					if q.Dismiss != nil {
						q.Dismiss(e)
					} else {
						q.Remove(e.Key)
					}
				}, func() {
					if q.RetryAction != nil {
						q.RetryAction(e)
						return
					}
					q.Retry(e.Key)
					retry(e)
				})
			}
		})
	})
	if panel != (ui.Element{}) {
		panel.AttachTo(b, ui.AnchorRight, ui.AnchorLeft).MarginStart(8).Width(min(332, w-76)).Padding(8)
	}
}

// Status and actions share the trailing edge so the name stays in place.
func row(c *ui.Context, e Entry, remove, retry func()) {
	p := theme.Of(c)
	phase := i18n.T(c, e.Label())
	if !e.Connected && !e.Terminal() {
		phase = i18n.T(c, "installation_offline", "phase", phase)
	}
	where := i18n.T(c, "installation_node")
	if e.Controller {
		where = i18n.T(c, "installation_controller")
	}
	status := phase + ", " + where
	measure := e.Measure()
	if measure != "" {
		status += ", " + measure
		if e.Speed > 0 {
			status += ", " + i18n.T(c, "installation_speed", "value", formatMiB(e.Speed))
		}
	}
	detail := e.Title + "\n" + status
	if e.Error != "" {
		detail += "\n" + e.Error
	}
	running := e.Active() && e.Connected
	label := phase
	if running && measure != "" {
		label = measure
	}
	item := ui.Row(c.Key(e.Key)).MinHeight(36).PaddingX(8).Gap(10).AlignItems(ui.Center).Label(detail).Radius(p.Radius)
	reveal := e.Actionable && (item.Hovered() || item.FocusWithin())
	if reveal {
		item.Background(p.Hover)
	}
	item.Children(func() {
		if running {
			v, measured := e.Measured()
			kit.RingSized(c, 16, 2, v, !measured, kit.Info, status)
		} else {
			icon, tone := icons.Clock, p.MutedForeground
			switch e.Status {
			case Failed:
				icon, tone = icons.CircleAlert, p.Danger
			case Uncertain:
				icon, tone = icons.CircleQuestion, p.Warning
			}
			ui.Icon(c, icon).FontSize(16).TextColor(tone).Shrink(0)
		}
		title := ui.Text(c, e.Title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		kit.Tooltip(c, title, detail)
		meta := ui.Row(c.Key("meta")).MinWidth(58).MaxWidthPercent(52).Justify(ui.End)
		if reveal {
			meta.Opacity(0)
		}
		meta.Children(func() {
			ui.Text(c, label).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.MutedForeground).Shrink(1)
		})
		if e.Actionable {
			actions := ui.Row(c.Key("actions")).Absolute().Right(2).Top(0).Bottom(0).AlignItems(ui.Center).Gap(2)
			if !reveal {
				actions.Opacity(0)
			}
			actions.Children(func() {
				if e.Retryable {
					kit.Action(c.Key("retry"), icons.Redo, i18n.T(c, "installation_retry"), false).OnClick(retry)
				}
				kit.Action(c.Key("remove"), icons.Close, i18n.T(c, "installation_remove"), false).OnClick(remove)
			})
		}
	})
}

// formatMiB writes bytes a second in MiB with one decimal.
func formatMiB(v float64) string { return strconv.FormatFloat(v/1048576, 'f', 1, 64) }

// ring is the progress ring around the installing arrow: a 1.5 DIP track and
// arc from the top, turning while unmeasured, at most 60 frames a second.
// Custom drawing: MyGo's Progress is a bar and its Spinner has spokes.
func ring(c *ui.Context, color ui.Color, value float64, spinning bool) {
	ui.Box(c.Key("ring")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Draw(func(pt *ui.Painter, r ui.Rect) {
		const width = 1.5
		rad := min(r.W, r.H)/2 - width/2
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		pt.StrokePath(circle(cx, cy, rad), width, color.Alpha(0.25))
		from, to := float32(0), float32(min(max(value, 0), 1))
		if spinning {
			pt.AnimationFrameRate(kit.FPS)
			from = float32(pt.Now().UnixMilli()%1000) / 1000 * 0.75
			to = from + 0.25
		}
		if to > from {
			pt.StrokePath(circle(cx, cy, rad).Trim(from, to), width, color)
		}
	})
}

// circle is a circle from its top, clockwise.
func circle(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	path := &ui.Path{}
	path.MoveTo(cx, cy-r)
	path.CubeTo(cx+r*k, cy-r, cx+r, cy-r*k, cx+r, cy)
	path.CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r)
	path.CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy)
	path.CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
	return path
}
