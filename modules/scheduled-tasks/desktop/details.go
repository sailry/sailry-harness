package scheduledtasksdesktop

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

func (ctrl *controller) currentPanelItemLocked() (TaskItem, string, []protocol.ScheduledTaskHistoryEntry, bool, bool, bool) {
	if ctrl.panel == nil {
		return TaskItem{}, "", nil, false, false, false
	}
	for _, it := range ctrl.items {
		if it.Task.ID == ctrl.panel.taskID {
			loaded := ctrl.historyTaskID == it.Task.ID && ctrl.historyLoaded
			var runs []protocol.ScheduledTaskHistoryEntry
			if loaded {
				for _, r := range ctrl.history {
					if r.Job.Handler == it.Task.ID {
						runs = append(runs, r)
					}
				}
			}
			return it, ctrl.panel.tab, runs, loaded, ctrl.historyMore, true
		}
	}
	return TaskItem{}, "", nil, false, false, false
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
		recordsLabel := t("scheduled_tasks_records")
		tabs := []string{"details", "records"}
		idx := max(slices.Index(tabs, tab), 0)

		ui.Row().Key("task-panel-header").Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
			kit.Segmented(c, "tabs", draftSignal(&idx, func() {
				ctrl.setPanelTab(tabs[idx])
			}), []string{t("scheduled_tasks_details"), recordsLabel}, kit.SegmentedProps{}).
				Label(t("scheduled_tasks_details"))
		})
	})
}

func (ctrl *controller) renderDetailsBody(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	type detail struct {
		item                               TaskItem
		tab, project, worktree, team, host string
		runs                               []protocol.ScheduledTaskHistoryEntry
		loaded, more, multiHost            bool
		day, next                          int64
		weekday                            uint8
	}
	now := func() int64 { changes.Get(); return ctrl.now().UnixMilli() }
	panel := ui.NewMemoFunc(func() detail {
		ms := now()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		item, tab, runs, loaded, more, ok := ctrl.currentPanelItemLocked()
		if !ok {
			return detail{}
		}
		d := detail{item: item, tab: tab, runs: runs, project: ctrl.projectNameLocked(item.Task.Project, t), day: startOfDay(ms, ctrl.loc).UnixMilli()}
		if tab == "records" {
			d.loaded, d.more = loaded, more
			return d
		}
		node := ctrl.executionNodeOf(item.Task)
		d.multiHost = len(ctrl.nodes) > 1
		if d.multiHost {
			d.host = ctrl.nodeLabelLocked(node)
		}
		d.team = ctrl.teamNameLocked(node, item.Task.Team, t)
		d.worktree = ctrl.worktreePathLocked(item.Task.Worktree, t)
		if weekly, ok := timingWeekly(item.Task.Timing); ok {
			d.weekday = WeeklyTodayWeekday(weekly, item.NextMs, ms, ctrl.loc)
		} else if next := Upcoming(item, ms, 1); len(next) > 0 {
			d.next = next[0]
		}
		return d
	}, sameProjection[detail])
	disabled := ui.NewMemo(func() bool {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.busy || ctrl.pending != nil
	})
	loading := ui.NewMemo(func() bool {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.loading
	})
	ui.Dynamic(func() {
		d := panel.Get()
		if d.tab == "" {
			return
		}
		p := theme.Of(c)
		item, tab, projName := d.item, d.tab, d.project
		nowMs := ctrl.now().UnixMilli()
		ui.ScrollView().Key("task-panel-scroll-"+item.Task.ID).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
				// Panel summary header.
				ui.Column().Key("summary").Style(style.Width(style.Fill), style.Gap(8), style.Padding(16, 16, 12, 16), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Border)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
						ui.Text(item.Task.Name).Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
						renderTaskStatusBadge(c, item, t)
					})
					ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(12)).Children(func() {
						ui.Text(FormatScheduleSummary(item.Task.Timing, nowMs, ctrl.loc, t)).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
						if ctrl.projectsEnabled || item.Task.Project != nil {
							ui.Row().Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0), style.Shrink(1)).Children(func() {
								ui.Icon(icons.Folder).Style(style.FontSize(12), style.TextColor(p.MutedForeground), style.Shrink(0))
								ui.Text(projName).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.TextColor(p.MutedForeground))
							})
						}
					})
				})

				if tab == "records" {
					ctrl.renderRecordsTab(c, item, d.runs, d.loaded, d.more, loading.Get, disabled.Get, nowMs, t)
				} else {
					ctrl.renderDetailsTab(c, item, d.runs, nowMs, projName, d.worktree, d.team, d.host, d.multiHost, t, now)
				}
			})
		})
	})
}

func (ctrl *controller) renderDetailsTab(
	c *ui.Context,
	item TaskItem,
	runs []protocol.ScheduledTaskHistoryEntry,
	nowMs int64,
	projName, wtPath, teamName, hostLabel string,
	multiHost bool,
	t Translate, now func() int64,
) {
	p := theme.Of(c)
	streak := FailureStreak(runs)

	ui.Column().Key("overview").Style(style.Width(style.Fill), style.Gap(16), style.Padding(12, 16, 24, 16)).Children(func() {
		// Consecutive failure streak card (when >= 2).
		if streak >= 2 {
			failed := runs[0]
			at := failed.Job.CreatedMs
			if failed.Job.StartedMs != nil {
				at = *failed.Job.StartedMs
			}
			ui.Row().Key("failure-streak").Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(10), style.Padding(12), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Danger.Alpha(0.35)), style.Background(p.Danger.Alpha(0.08))).Children(func() {
				ui.Icon(icons.CircleAlert).Style(style.FontSize(16), style.TextColor(p.Danger), style.Shrink(0))
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
					ui.Text(t("scheduled_tasks_last_failed")).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
					if failed.Job.Error != nil && failed.Job.Error.Message != "" {
						ui.Text(failed.Job.Error.Message).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.Foreground))
					}
					meta := FormatWhen(at, nowMs, ctrl.loc, t) + " · " + t("scheduled_tasks_failed_streak", "count", streak)
					ui.Text(meta).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				})
			})
		}

		// Visual schedule card.
		ctrl.renderScheduleCard(c, item, nowMs, t, now)

		// Facts list.
		ctrl.renderFacts(c, item, runs, nowMs, projName, wtPath, teamName, hostLabel, multiHost, t, now)

		// Prompt section with Copy button.
		renderDetailSection(c, "prompt", t("scheduled_tasks_prompt"), func() {
			kit.IconButton(c, icons.Copy, t("scheduled_tasks_copy"), 24, false).Key("copy").OnClick(func() {
				if ctrl.services.WriteClipboard != nil {
					if err := ctrl.services.WriteClipboard(item.Task.Prompt); err != nil {
						kit.Toast(c, kit.Failed, err.Error())
					} else {
						kit.Copied(c)
					}
				}
			})
		}, func() {
			ui.Box().Key("prompt-box").Style(style.Width(style.Fill), style.Radius(p.Radius), style.Background(p.Muted), style.Padding(10, 12)).Children(func() {
				ui.Text(item.Task.Prompt).Style(style.FontSize(kit.RowFont), style.MaxLines(5), style.TextColor(p.Foreground))
			})
		})

		// Last 14 runs bar strip.
		recentCount := min(len(runs), recentStripLimit)
		recent := make([]protocol.ScheduledTaskHistoryEntry, recentCount)
		for i := range recentCount {
			recent[i] = runs[recentCount-1-i]
		}
		renderDetailSection(c, "recent", t("scheduled_tasks_recent", "count", recentStripLimit), func() {
			if tags := RecentSummaryTags(recent, t); len(tags) > 0 {
				kit.Tags(c, tags...)
			} else {
				ui.Text(t("scheduled_tasks_no_runs")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}
		}, func() {
			if len(recent) == 0 {
				return
			}
			ui.Row().Key("strip").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for _, run := range recent {
					col := runStatusColor(run.Job.Status, p)
					bar := ui.Box().Key(run.Job.ID.String()).Style(style.Grow(1), style.MinWidth(0), style.Height(22), style.Radius(4), style.Background(col))
					if run.Job.Status == protocol.DispatchStatusCancelled {
						bar.Style(style.Opacity(0.6))
					}
				}
			})
		})

		// Upcoming 5 runs.
		upcomingTimes := Upcoming(item, nowMs, 5)
		renderDetailSection(c, "upcoming", t("scheduled_tasks_upcoming"), nil, func() {
			if !item.Task.Enabled {
				ui.Text(t("scheduled_tasks_resume_note")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				return
			}
			if len(upcomingTimes) == 0 {
				ui.Text(t("scheduled_tasks_no_upcoming")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				return
			}
			ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for i, at := range upcomingTimes {
					ui.Row().Key(i).Style(style.Width(style.Fill), style.Height(24), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(12)).Children(func() {
						ui.Text(FormatWhen(at, nowMs, ctrl.loc, t)).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.TextColor(p.Foreground))
						ui.Text(func() string { return FormatRelative(at, now(), ctrl.loc, t) }).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
					})
				}
			})
		})
	})
}

func (ctrl *controller) renderScheduleCard(c *ui.Context, item TaskItem, nowMs int64, t Translate, now func() int64) {
	p := theme.Of(c)
	nextList := Upcoming(item, nowMs, 1)
	nextValue := "—"
	if !item.Task.Enabled {
		nextValue = t("scheduled_tasks_paused")
	} else if len(nextList) > 0 {
		nextValue = FormatWhen(nextList[0], nowMs, ctrl.loc, t)
	}

	var hero, side string
	var footerCells [][2]string

	if every, ok := timingEvery(item.Task.Timing); ok {
		hero = FormatInterval(every.IntervalMs, t)
		side = t("scheduled_tasks_fixed_interval")
		footerCells = [][2]string{
			{t("scheduled_tasks_start"), FormatWhen(every.AnchorMs, nowMs, ctrl.loc, t)},
			{t("scheduled_tasks_next"), nextValue},
		}
	} else if weekly, ok := timingWeekly(item.Task.Timing); ok {
		hero = FormatWallClock(weekly.Hour, weekly.Minute)
		if len(weekly.Weekdays) == 1 {
			side = t("scheduled_tasks_weekly_days_one")
		} else {
			side = t("scheduled_tasks_weekly_days_other", "count", len(weekly.Weekdays))
		}
		footerCells = [][2]string{
			{t("scheduled_tasks_timezone"), weekly.Timezone},
			{t("scheduled_tasks_next"), nextValue},
		}
	} else if once, ok := timingOnce(item.Task.Timing); ok {
		hero = FormatClock(once.AtMs, false, ctrl.loc)
		side = t("scheduled_tasks_once")
		footerCells = [][2]string{
			{t("scheduled_tasks_next"), nextValue},
		}
	}

	ui.Column().Key("plan-card").Style(style.Width(style.Fill), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Muted), style.Overflow(style.Clip)).Children(func() {
		// Hero row.
		ui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Justify(style.SpaceBetween), style.Gap(8), style.Padding(12, 12, 8, 12)).Children(func() {
			ui.Text(hero).Style(style.FontSize(22), style.Font("monospace"), style.TextColor(p.Foreground))
			ui.Text(side).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
		})

		// Mode-specific visual body.
		if weekly, ok := timingWeekly(item.Task.Timing); ok {
			today := WeeklyTodayWeekday(weekly, item.NextMs, nowMs, ctrl.loc)
			ui.Row().Key("plan-days").Style(style.Width(style.Fill), style.Gap(4), style.Padding(0, 12, 12, 12)).Children(func() {
				for day := uint8(1); day <= 7; day++ {
					active := slices.Contains([]byte(weekly.Weekdays), day)
					isToday := day == today
					labelColor := p.MutedForeground
					if isToday {
						labelColor = p.Foreground
					}
					ui.Column().Key(day).Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
						ui.Text(t(fmt.Sprintf("scheduled_tasks_weekday_%d", day))).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(labelColor))
						pillBg := p.Background
						if active {
							pillBg = p.Primary.Alpha(0.16)
						}
						pill := ui.Row().Style(style.Width(style.Fill), style.Height(32), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(pillBg))
						if isToday {
							pill.Style(style.BorderWidth(1), style.BorderColor(p.Ring))
						}
						pill.Children(func() {
							if active {
								ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(p.Primary))
							} else {
								ui.Box().Style(style.Width(8), style.Height(2), style.Radius(1), style.Background(p.Border))
							}
						})
					})
				}
			})
		} else if every, ok := timingEvery(item.Task.Timing); ok {
			strip := ComputeRibbon(every, nowMs, ctrl.loc, 96)
			start := startOfDay(nowMs, ctrl.loc).UnixMilli()
			progress := ui.NewMemo(func() float64 { return min(1, max(0, float64(now()-start)/float64(DayMs))) })
			ui.Column().Key("plan-ribbon").Style(style.Width(style.Fill), style.Gap(6), style.Padding(0, 12, 12, 12)).Children(func() {
				ui.Box().Key("band").Style(style.Width(style.Fill), style.Height(30), style.Radius(6), style.Background(p.Background), style.Overflow(style.Clip)).Draw(func(painter *ui.Painter, bounds ui.Rect) {
					if bounds.W <= 0 || bounds.H <= 0 {
						return
					}
					nowX := bounds.X + float32(progress.Get())*bounds.W
					painter.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, W: max(nowX-bounds.X, 0), H: bounds.H}, p.Primary.Alpha(0.08), 0)
					for _, frac := range strip.Ticks {
						col := p.Primary
						if frac <= progress.Get() {
							col = p.Primary.Alpha(0.6)
						}
						tx := bounds.X + float32(frac)*bounds.W
						painter.Fill(ui.Rect{X: tx, Y: bounds.Y + 7, W: 3, H: max(bounds.H-14, 2)}, col, 1)
					}
					painter.Fill(ui.Rect{X: nowX - 1, Y: bounds.Y + 2, W: 2, H: max(bounds.H-4, 2)}, p.Foreground, 1)
				})
				ui.Row().Style(style.Width(style.Fill), style.Justify(style.SpaceBetween)).Children(func() {
					for _, hour := range []string{"00", "06", "12", "18", "24"} {
						ui.Text(hour).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.TextColor(p.MutedForeground))
					}
				})
			})
		} else if once, ok := timingOnce(item.Task.Timing); ok {
			dt := time.UnixMilli(once.AtMs).In(ctrl.loc)
			monthLabel := t(fmt.Sprintf("scheduled_tasks_month_%d", int(dt.Month())))
			weekdayLabel := t(fmt.Sprintf("scheduled_tasks_weekday_%d", isoWeekday(dt.Weekday())))
			ui.Row().Key("plan-once").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12), style.Padding(0, 12, 12, 12)).Children(func() {
				ui.Column().Style(style.Width(46), style.Shrink(0), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Background), style.Overflow(style.Clip), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(2, 0), style.Background(p.Primary)).Children(func() {
						ui.Text(monthLabel).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.PrimaryForeground))
					})
					ui.Text(strconv.Itoa(dt.Day())).Style(style.FontSize(kit.DialogTitleFont), style.Font("monospace"), style.Padding(4, 0), style.TextColor(p.Foreground))
				})
				ui.Text(weekdayLabel+" "+FormatClock(once.AtMs, false, ctrl.loc)).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
			})
		}

		// Footer metadata strip.
		if len(footerCells) > 0 {
			ui.Row().Key("plan-footer").Style(style.Width(style.Fill), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border)).Children(func() {
				for i, cell := range footerCells {
					box := ui.Column().Key(i).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2), style.Padding(8, 12))
					if i > 0 {
						box.Style(style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Border))
					}
					box.Children(func() {
						ui.Text(cell[0]).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
						ui.Text(cell[1]).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.Foreground))
					})
				}
			})
		}
	})
}

func (ctrl *controller) renderFacts(
	c *ui.Context,
	item TaskItem,
	runs []protocol.ScheduledTaskHistoryEntry,
	nowMs int64,
	projName, wtPath, teamName, hostLabel string,
	multiHost bool,
	t Translate, now func() int64,
) {
	p := theme.Of(c)
	nextList := Upcoming(item, nowMs, 1)
	nextVal := "—"
	nextNote := ui.NewMemo(func() string {
		if len(nextList) > 0 {
			return FormatRelative(nextList[0], now(), ctrl.loc, t)
		}
		return ""
	})
	if !item.Task.Enabled {
		nextVal = t("scheduled_tasks_paused")
	} else if len(nextList) > 0 {
		nextVal = FormatWhen(nextList[0], nowMs, ctrl.loc, t)
	}

	lastVal := t("scheduled_tasks_never_run")
	lastNote := ""
	var lastDot *style.Color
	if len(runs) > 0 {
		at := runs[0].Job.CreatedMs
		if runs[0].Job.StartedMs != nil {
			at = *runs[0].Job.StartedMs
		}
		lastVal = FormatWhen(at, nowMs, ctrl.loc, t)
		lastNote = t(RunLabelKey(runs[0].Job.Status))
		col := runStatusColor(runs[0].Job.Status, p)
		lastDot = &col
	}

	ui.Column().Key("facts").Style(style.Width(style.Fill), style.Gap(2), style.Padding(12, 0, 0, 0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border)).Children(func() {
		ui.Dynamic(func() { renderFactRow(c, "next", t("scheduled_tasks_next_run"), nextVal, nextNote.Get(), nil, nil) })
		renderFactRow(c, "last", t("scheduled_tasks_last_run"), lastVal, lastNote, lastDot, nil)
		if ctrl.projectsEnabled || item.Task.Project != nil {
			renderFactRow(c, "project", t("scheduled_tasks_project"), projName, "", nil, icons.Folder)
		}
		if item.Task.Project != nil {
			renderFactRow(c, "worktree", t("scheduled_tasks_worktree"), wtPath, "", nil, nil)
		}
		if multiHost {
			renderFactRow(c, "host", t("scheduled_tasks_execution_host"), hostLabel, "", nil, nil)
		}
		if item.Task.Config.Model != "" {
			modelText := item.Task.Config.Model
			eff := effortString(item.Task.Config.Effort)
			if eff != "" && eff != "default" {
				modelText += " " + eff
			}
			renderFactRow(c, "model", t("scheduled_tasks_model"), modelText, "", nil, nil)
		}
		execMode := item.Task.Execution
		if execMode == "" {
			execMode = protocol.ConversationExecutionTeam
		}
		execText := teamName
		if execMode == protocol.ConversationExecutionModel {
			execText = t("scheduled_tasks_model")
		}
		renderFactRow(c, "execution", t("scheduled_tasks_execution"), execText, "", nil, nil)
		statusText := t("scheduled_tasks_paused")
		statusDot := p.MutedForeground
		if item.Task.Enabled {
			statusText = t("scheduled_tasks_enabled")
			statusDot = p.Success
		}
		renderFactRow(c, "status", t("scheduled_tasks_status"), statusText, "", &statusDot, nil)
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

func renderDetailSection(c *ui.Context, key, title string, trailing, body func()) {
	p := theme.Of(c)
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 0, 0, 0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			ui.Text(title).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
			if trailing != nil {
				trailing()
			}
		})
		if body != nil {
			body()
		}
	})
}

func (ctrl *controller) renderRecordsTab(
	c *ui.Context,
	item TaskItem,
	runs []protocol.ScheduledTaskHistoryEntry,
	loaded, more bool, loading, disabled func() bool,
	nowMs int64,
	t Translate,
) {
	p := theme.Of(c)
	if !loaded {
		ui.Row().Key("records-loading").Style(style.Width(style.Fill), style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.Loader(c, 22)
		})
		return
	}
	if len(runs) == 0 {
		ui.Box().Key("records-empty").Style(style.Width(style.Fill), style.Padding(12)).Children(func() {
			kit.Result(c, kit.ResultProps{Icon: icons.Calendar, Title: t("scheduled_tasks_no_runs")})
		})
		return
	}

	fallbackNode := ctrl.executionNodeOf(item.Task)
	ui.Column().Key("records-timeline").Style(style.Width(style.Fill), style.Padding(12, 12, 24, 12)).Children(func() {
		lastDay := ""
		for i, run := range runs {
			at := run.Job.CreatedMs
			if run.Job.StartedMs != nil {
				at = *run.Job.StartedMs
			}
			day := FormatDayLabel(at, nowMs, ctrl.loc, t)
			if day != lastDay {
				lastDay = day
				renderTimelineRail(c, fmt.Sprintf("day-%d", i), false, 10, func() {
					ui.Box().Style(style.Margin(4, 0, 0, 0), style.Width(8), style.Height(8), style.Shrink(0), style.Radius(4), style.BorderWidth(2), style.BorderColor(p.Border), style.Background(p.Background))
				}, func() {
					ui.Text(day).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				})
			}

			run := run
			isLast := i == len(runs)-1 && !more
			failed := run.Job.Status == protocol.DispatchStatusFailed
			stoppable := run.Job.Status == protocol.DispatchStatusQueued || (run.Job.Status == protocol.DispatchStatusRunning && run.Turn != nil)
			renderTimelineRail(c, "run-"+run.Job.ID.String(), isLast, 12, func() {
				ui.Box().Style(style.Margin(11, 0, 0, 0), style.Width(12), style.Height(12), style.Shrink(0), style.Radius(6), style.Background(runStatusColor(run.Job.Status, p)))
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
						ui.Text(t(RunLabelKey(run.Job.Status))).Style(style.FontSize(kit.RowFont), style.TextColor(titleCol))
						ui.Text(FormatClock(at, true, ctrl.loc)).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.TextColor(p.MutedForeground))
						ui.Spacer()
						if stoppable {
							label := t("scheduled_tasks_stop")
							if run.Job.Status == protocol.DispatchStatusQueued {
								label = t("scheduled_tasks_cancel")
							}
							kit.IconButton(c, icons.Square, label, 24, false).Key("stop").Disabled(disabled).OnClick(func() {
								ctrl.cancelOrStopRun(run, fallbackNode)
							})
						}
						if run.Session != nil {
							sess := *run.Session
							targetNode := run.ExecutionNode
							if targetNode == (protocol.NodeID{}) {
								targetNode = fallbackNode
							}
							kit.IconButton(c, icons.ExternalLink, t("scheduled_tasks_open"), 24, false).Key("open").OnClick(func() {
								if ctrl.services.OpenSession != nil {
									ctrl.services.OpenSession(targetNode, sess)
								}
							})
						}
					})
					if run.Job.Error != nil && run.Job.Error.Message != "" {
						errCol := p.MutedForeground
						if failed {
							errCol = p.Danger
						}
						ui.Text(run.Job.Error.Message).Style(style.FontSize(kit.CaptionFont), style.TextColor(errCol))
					}
				})
			})
		}
		if more {
			ui.Row().Key("load-more").Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(8, 0, 0, 0)).Children(func() {
				ui.Dynamic(func() {
					kit.SecondaryBusy(c, t("scheduled_tasks_load_more"), loading()).Key("btn").OnClick(ctrl.loadMoreHistory)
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

func runStatusColor(status protocol.DispatchStatus, p *theme.Palette) style.Color {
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
