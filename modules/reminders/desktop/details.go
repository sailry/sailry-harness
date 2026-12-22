package remindersdesktop

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	detailDefaultWidth = 380
	detailMinWidth     = 320
)

func (ctrl *controller) currentPanelItemLocked() (ReminderItem, string, []protocol.DispatchJob, bool, bool) {
	if ctrl.panel == nil {
		return ReminderItem{}, "", nil, false, false
	}
	for _, it := range ctrl.items {
		if it.Reminder.ID == ctrl.panel.reminderID {
			loaded := ctrl.historyID == it.Reminder.ID && ctrl.historyLoaded
			var jobs []protocol.DispatchJob
			if loaded {
				for _, job := range ctrl.history {
					if job.Handler == it.Reminder.ID {
						jobs = append(jobs, job)
					}
				}
			}
			return it, ctrl.panel.tab, jobs, loaded, true
		}
	}
	return ReminderItem{}, "", nil, false, false
}

func (ctrl *controller) renderDetailsHeader(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	selected := ui.NewMemo(func() string {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		if ctrl.panel == nil {
			return ""
		}
		return ctrl.panel.tab
	})
	ui.Dynamic(func() {
		tab := selected.Get()
		if tab == "" {
			return
		}
		recordsLabel := t("reminders_records")
		tabs := []string{"details", "records"}
		idx := max(slices.Index(tabs, tab), 0)

		ui.Row().Key("reminder-panel-header").Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
			kit.Segmented(c, "tabs", draftSignal(&idx, func() {
				ctrl.setPanelTab(tabs[idx])
			}), []string{t("reminders_details"), recordsLabel}, kit.SegmentedProps{}).
				Label(t("reminders_details"))
		})
	})
}

func (ctrl *controller) renderDetailsBody(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	type detail struct {
		item         ReminderItem
		tab, project string
		jobs         []protocol.DispatchJob
		loaded, late bool
		day          int64
	}
	now := func() int64 { changes.Get(); return ctrl.now().UnixMilli() }
	panel := ui.NewMemoFunc(func() detail {
		ms := now()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		item, tab, jobs, loaded, ok := ctrl.currentPanelItemLocked()
		if !ok {
			return detail{}
		}
		d := detail{item: item, tab: tab, project: ctrl.projectNameLocked(item.Reminder.Project, t), day: startOfDay(ms, ctrl.loc).UnixMilli(), late: IsOverdue(item.Reminder, ms)}
		if tab == "records" {
			d.jobs, d.loaded = jobs, loaded
		}
		return d
	}, sameProjection[detail])
	ui.Dynamic(func() {
		d := panel.Get()
		if d.tab == "" {
			return
		}
		p := theme.Of(c)
		item, tab, projName := d.item, d.tab, d.project
		nowMs := ctrl.now().UnixMilli()
		status := ReminderStatus(item.Reminder, nowMs)
		ui.ScrollView().Key("reminder-panel-scroll-"+item.Reminder.ID).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
				// Summary header.
				ui.Column().Key("summary").Style(style.Width(style.Fill), style.Gap(8), style.Padding(16, 16, 12, 16), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Border)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
						ui.Text(item.Reminder.Title).Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
						kit.Badge(c, t(status.LabelKey), status.Tone)
					})
					if ctrl.projectsEnabled || item.Reminder.Project != nil {
						ui.Row().Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0)).Children(func() {
							ui.Icon(icons.Folder).Style(style.FontSize(12), style.TextColor(p.MutedForeground), style.Shrink(0))
							ui.Text(projName).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
						})
					}
				})

				if tab == "records" {
					ctrl.renderRecordsTab(c, d.jobs, d.loaded, nowMs, t)
				} else {
					ctrl.renderDetailsTab(c, item, nowMs, projName, t, now)
				}
			})
		})
	})
}

func (ctrl *controller) renderDetailsTab(c *ui.Context, item ReminderItem, nowMs int64, projName string, t Translate, now func() int64) {
	p := theme.Of(c)
	late := IsOverdue(item.Reminder, nowMs)

	ui.Column().Key("overview").Style(style.Width(style.Fill), style.Gap(16), style.Padding(12, 16, 24, 16)).Children(func() {
		// Colored calendar tile card.
		bandColor := p.Primary
		bandText := p.PrimaryForeground
		switch {
		case item.Reminder.DueMs == nil:
			bandColor = p.MutedForeground
			bandText = p.Background
		case item.Reminder.Completed:
			bandColor = p.Success
		case late:
			bandColor = p.Danger
		}
		monthStr := "—"
		dayStr := "—"
		if item.Reminder.DueMs != nil {
			dt := time.UnixMilli(*item.Reminder.DueMs).In(ctrl.loc)
			monthStr = t(fmt.Sprintf("reminders_month_%d", int(dt.Month())))
			dayStr = strconv.Itoa(dt.Day())
		}

		ui.Row().Key("due-card").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12), style.Padding(12), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Muted)).Children(func() {
			ui.Column().Key("tile").Style(style.Width(46), style.Shrink(0), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Background), style.Overflow(style.Clip), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(2, 0), style.Background(bandColor)).Children(func() {
					ui.Text(monthStr).Style(style.FontSize(kit.CaptionFont), style.TextColor(bandText))
				})
				ui.Text(dayStr).Style(style.FontSize(kit.DialogTitleFont), style.Font("monospace"), style.Padding(4, 0), style.TextColor(p.Foreground))
			})
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
				if item.Reminder.DueMs == nil {
					ui.Text(t("reminders_no_due")).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
					ui.Text(t("reminders_no_notice")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				} else {
					at := *item.Reminder.DueMs
					ui.Text(FormatDate(at, ctrl.loc, t)+" "+FormatClock(at, false, ctrl.loc)).Style(style.FontSize(14), style.Font("monospace"), style.TextColor(p.Foreground))
					relCol := p.MutedForeground
					if late {
						relCol = p.Danger
					}
					ui.Text(func() string { return FormatRelative(at, now(), t) }).Style(style.FontSize(kit.CaptionFont), style.TextColor(relCol))
				}
			})
		})

		// Facts: Status, Reminder notice, Project.
		statusLabel := t("reminders_pending")
		statusDot := p.Warning
		if item.Reminder.Completed {
			statusLabel = t("reminders_completed")
			statusDot = p.Success
		}
		noticeLabel := t("reminders_none")
		noticeNote := ""
		var noticeDot *style.Color
		if item.Reminder.NotifiedMs != nil {
			noticeLabel = t("reminders_notified")
			noticeNote = FormatWhen(*item.Reminder.NotifiedMs, nowMs, ctrl.loc, t)
			col := p.Success
			noticeDot = &col
		} else if item.Reminder.DueMs != nil && !item.Reminder.Completed {
			noticeLabel = t("reminders_waiting")
			col := p.Info
			noticeDot = &col
		}

		ui.Column().Key("facts").Style(style.Width(style.Fill), style.Gap(2), style.Padding(12, 0, 0, 0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border)).Children(func() {
			renderFactRow(c, "status", t("reminders_status"), statusLabel, "", &statusDot, nil)
			renderFactRow(c, "notice", t("reminders_reminder"), noticeLabel, noticeNote, noticeDot, nil)
			if ctrl.projectsEnabled || item.Reminder.Project != nil {
				renderFactRow(c, "project", t("reminders_project"), projName, "", nil, icons.Folder)
			}
		})

		// Notes.
		ui.Box().Key("notes-section").Style(style.Width(style.Fill), style.Padding(12, 0, 0, 0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border)).Children(func() {
			if item.Reminder.Message != "" {
				ui.Box().Style(style.Width(style.Fill), style.Radius(p.Radius), style.Background(p.Muted), style.Padding(10, 12)).Children(func() {
					ui.Text(item.Reminder.Message).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
				})
			} else {
				ui.Text(t("reminders_no_notes")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}
		})
	})
}

func renderFactRow(c *ui.Context, key, label, value, note string, dot *style.Color, icon *ui.SVG) {
	p := theme.Of(c)
	ui.Row().Key(key).Style(style.Width(style.Fill), style.MinHeight(28), style.Align(style.Center), style.Gap(12)).Children(func() {
		ui.Text(label).Style(style.Width(76), style.Shrink(0), style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
			if dot != nil {
				ui.Box().Style(style.Width(8), style.Height(8), style.Shrink(0), style.Radius(4), style.Background(*dot))
			}
			if icon != nil {
				ui.Icon(icon).Style(style.FontSize(13), style.TextColor(p.MutedForeground), style.Shrink(0))
			}
			ui.Text(value).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
			if note != "" {
				ui.Text(note).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
			}
		})
	})
}

func (ctrl *controller) renderRecordsTab(c *ui.Context, jobs []protocol.DispatchJob, loaded bool, nowMs int64, t Translate) {
	p := theme.Of(c)
	if !loaded {
		ui.Row().Key("records-loading").Style(style.Width(style.Fill), style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.Loader(c, 22)
		})
		return
	}
	if len(jobs) == 0 {
		ui.Box().Key("records-empty").Style(style.Width(style.Fill), style.Padding(12)).Children(func() {
			kit.Result(c, kit.ResultProps{Icon: icons.Bell, Title: t("reminders_no_records")})
		})
		return
	}

	ui.Column().Key("records-timeline").Style(style.Width(style.Fill), style.Padding(12, 12, 24, 12)).Children(func() {
		lastDay := ""
		for i, job := range jobs {
			at := DeliveryTime(job)
			day := FormatDayLabel(at, nowMs, ctrl.loc, t)
			if day != lastDay {
				lastDay = day
				renderTimelineRail(c, fmt.Sprintf("day-%d", i), false, 10, func() {
					ui.Box().Style(style.Margin(4, 0, 0, 0), style.Width(8), style.Height(8), style.Shrink(0), style.Radius(4), style.BorderWidth(2), style.BorderColor(p.Border), style.Background(p.Background))
				}, func() {
					ui.Text(day).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				})
			}

			isLast := i == len(jobs)-1
			failed := job.Status == protocol.DispatchStatusFailed
			renderTimelineRail(c, "job-"+job.ID.String(), isLast, 12, func() {
				ui.Box().Style(style.Margin(11, 0, 0, 0), style.Width(12), style.Height(12), style.Shrink(0), style.Radius(6), style.Background(deliveryStatusColor(job.Status, p)))
			}, func() {
				borderCol := p.Border
				bgCol := p.Muted
				titleCol := p.Foreground
				if failed {
					borderCol = p.Danger.Alpha(0.25)
					bgCol = p.Danger.Alpha(0.08)
					titleCol = p.Danger
				}
				ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Padding(8, 10), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(borderCol), style.Background(bgCol)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
						ui.Text(t(DeliveryLabelKey(job.Status))).Style(style.FontSize(kit.RowFont), style.TextColor(titleCol))
						ui.Text(FormatClock(at, true, ctrl.loc)).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.TextColor(p.MutedForeground))
					})
					if job.Error != nil && job.Error.Message != "" {
						errCol := p.MutedForeground
						if failed {
							errCol = p.Danger
						}
						ui.Text(job.Error.Message).Style(style.FontSize(kit.CaptionFont), style.TextColor(errCol))
					}
				})
			})
		}
	})
}

func renderTimelineRail(c *ui.Context, key string, last bool, bottomPad float32, nodeFn, bodyFn func()) {
	p := theme.Of(c)
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Align(style.Stretch), style.Gap(10)).Children(func() {
		ui.Column().Style(style.Width(14), style.Shrink(0), style.Align(style.Center)).Children(func() {
			nodeFn()
			if !last {
				ui.Box().Style(style.Grow(1), style.Width(2), style.MinHeight(10), style.Margin(4, 0, 0, 0), style.Radius(1), style.Background(p.Border))
			}
		})
		ui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Padding(0, 0, bottomPad, 0)).Children(bodyFn)
	})
}

func deliveryStatusColor(status protocol.DispatchStatus, p *theme.Palette) style.Color {
	switch status {
	case protocol.DispatchStatusCompleted:
		return p.Success
	case protocol.DispatchStatusFailed:
		return p.Danger
	case protocol.DispatchStatusRunning, protocol.DispatchStatusQueued:
		return p.Info
	case protocol.DispatchStatusUnknown:
		return p.Warning
	default:
		return p.MutedForeground
	}
}
