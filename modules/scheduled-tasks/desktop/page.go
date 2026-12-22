package scheduledtasksdesktop

import (
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const editorDialogWidth = 560

func (ctrl *controller) render(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	ui.Watch(changes.Get, func(_, _ uint64) { ctrl.flushToasts(c) })
	ui.Dynamic(func() { ctrl.renderList(c, changes) })
	// List refreshes and history notifications must not replace a focused editor.
	type editorKey struct {
		editor        *editorState
		busy, pending bool
	}
	editor := ui.NewMemo(func() editorKey {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return editorKey{ctrl.editor, ctrl.busy, ctrl.pending != nil}
	})
	ui.Dynamic(func() {
		if editor.Get().editor == nil {
			return
		}
		ctrl.renderEditorDialog(c, t, changes)
	})
	ui.DynamicOn(func() *TaskItem {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.deleting
	}, func(deleting *TaskItem) {
		if deleting != nil {
			ctrl.renderDeleteConfirm(c, t, deleting)
		}
	})
}

func sameProjection[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

type taskRow struct {
	item           TaskItem
	tab, project   string
	host, schedule string
	multiHost      bool
}

type projectFilter struct {
	selected string
	options  []kit.SelectOption
}

type recoveryBanner struct {
	visible, busy bool
	message       string
}

type taskList struct {
	ids               []string
	rows              map[string]taskRow
	loading, disabled bool
	filter            projectFilter
	recovery          recoveryBanner
}

// Read a consistent controller snapshot. The toolbar, membership and
// individual cards below each follow just the values they display.
func (ctrl *controller) listState(t Translate, nowMs int64) taskList {
	ctrl.mu.Lock()
	defer ctrl.mu.Unlock()
	state := taskList{
		loading:  !ctrl.loaded && ctrl.loading,
		disabled: ctrl.busy || ctrl.pending != nil,
		rows:     make(map[string]taskRow, len(ctrl.items)),
	}

	if ctrl.projectsEnabled {
		state.filter = projectFilter{ctrl.projFilter, ctrl.projectFilterOptions(ctrl.projects, ctrl.items, t)}
	}
	if ctrl.editor == nil && ctrl.deleting == nil && ctrl.pending != nil {
		state.recovery = recoveryBanner{true, ctrl.busy, ctrl.pending.errorKey}
	}
	for _, item := range ctrl.items {
		project := item.Task.Project
		if ctrl.projectsEnabled && ctrl.projFilter != "all" {
			if project == nil && ctrl.projFilter != "none" || project != nil && project.String() != ctrl.projFilter {
				continue
			}
		}
		id := item.Task.ID
		row := taskRow{item: item, project: ctrl.projectNameLocked(project, t)}
		if ctrl.panel != nil && ctrl.panel.taskID == id {
			row.tab = ctrl.panel.tab
		}

		row.multiHost = len(ctrl.nodes) > 1
		if row.multiHost {
			row.host = ctrl.nodeLabelLocked(ctrl.executionNodeOf(item.Task))
		}
		row.schedule = FormatScheduleSummary(item.Task.Timing, nowMs, ctrl.loc, t)
		state.ids = append(state.ids, id)

		state.rows[id] = row
	}
	return state
}

func (ctrl *controller) renderList(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	state := ui.NewMemoFunc(func() taskList {
		changes.Get()
		return ctrl.listState(t, ctrl.now().UnixMilli())
	}, nil)
	disabled := ui.NewMemo(func() bool { return state.Get().disabled })
	recovery := ui.NewMemo(func() recoveryBanner { return state.Get().recovery })
	filter := ui.NewMemoFunc(func() projectFilter { return state.Get().filter }, sameProjection[projectFilter])
	ids := ui.NewMemoFunc(func() []string { return state.Get().ids }, slices.Equal[[]string])
	rows := func(order func() []string) {
		ui.For(order, func(id string) string { return id }, func(id string) {
			data := ui.NewMemoFunc(func() taskRow { return state.Get().rows[id] }, sameProjection[taskRow])
			ui.Dynamic(func() {
				if row := data.Get(); row.item.Task.ID == id {
					ctrl.renderTaskCard(c, row, disabled.Get, changes, t)
				}
			})
		})
	}
	type section struct{ loading, empty bool }
	display := ui.NewMemo(func() section { return section{state.Get().loading, len(ids.Get()) == 0} })
	kit.Page(c, "scheduled-tasks-page", t("scheduled_tasks_title"), t("scheduled_tasks_description"), func() {
		// Toolbar: optional Project filter + New task button.
		toolbarJustify := style.End
		if ctrl.projectsEnabled {
			toolbarJustify = style.SpaceBetween
		}
		ui.Row().Key("toolbar").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Justify(toolbarJustify), style.Gap(12)).Children(func() {
			if ctrl.projectsEnabled {
				ui.Dynamic(func() {
					f := filter.Get()
					selectedFilter := f.selected
					el := kit.SelectField(c, "tasks-project-filter", draftSignal(&selectedFilter, func() {
						ctrl.mu.Lock()
						ctrl.projFilter = selectedFilter
						ctrl.mu.Unlock()
						ctrl.wake()
					}), kit.SelectProps{
						Label:       t("scheduled_tasks_project"),
						Placeholder: t("scheduled_tasks_all_projects"),
						Options:     f.options,
					}).Key("project-filter")
					el.Style(style.Width(200), style.MaxWidth(style.Percent(100)))
				})
			}
			kit.Primary(c, t("scheduled_tasks_create"), false).Disabled(disabled.Get).Key("create").Children(func() {
				ui.Text(t("scheduled_tasks_create")).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			}).OnClick(func() {
				ctrl.openEditor(nil)
			})
		})

		// Uncertain durable mutation recovery banner.
		ui.Dynamic(func() {
			state := recovery.Get()
			if !state.visible {
				return
			}
			busy := state.busy
			msgKey := state.message
			if msgKey == "" {
				msgKey = "scheduled_tasks_unknown"
			}
			kit.Alert(c, "pending-banner", kit.Caution, t(msgKey), func() {
				ui.Row().Style(style.Shrink(0), style.Gap(8)).Children(func() {
					kit.SecondaryBusy(c, t("scheduled_tasks_retry"), busy).Key("retry").OnClick(ctrl.retryPending)
					kit.Secondary(c, t("scheduled_tasks_cancel")).Key("cancel").Disabled(busy).OnClick(ctrl.dismissPending)
				})
			})
		})

		ui.Dynamic(func() {
			if display.Get().loading {
				kit.Card(c, func() {
					ui.Row().Style(style.Width(style.Fill), style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						kit.Loader(c, 24)
					})
				})
				return
			}
			if display.Get().empty {
				kit.Result(c, kit.ResultProps{
					Icon:  icons.Calendar,
					Title: t("scheduled_tasks_empty"),
					Card:  true,
				})
				return
			}
			ui.Column().Key("task-list").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				rows(ids.Get)
			})
		})
	})
}

func (ctrl *controller) projectFilterOptions(projects []projectOption, items []TaskItem, t Translate) []kit.SelectOption {
	opts := []kit.SelectOption{
		{Value: "all", Label: t("scheduled_tasks_all_projects")},
		{Value: "none", Label: t("scheduled_tasks_no_project")},
	}
	seen := map[string]bool{}
	for _, pr := range projects {
		id := pr.Project.ID.String()
		if seen[id] {
			continue
		}
		seen[id] = true
		opts = append(opts, kit.SelectOption{Value: id, Label: pr.Project.Name})
	}
	for _, it := range items {
		if it.Task.Project == nil {
			continue
		}
		id := it.Task.Project.String()
		if seen[id] {
			continue
		}
		seen[id] = true
		opts = append(opts, kit.SelectOption{Value: id, Label: t("scheduled_tasks_unavailable")})
	}
	return opts
}

func (ctrl *controller) renderTaskCard(c *ui.Context, row taskRow, disabled func() bool, changes *ui.Signal[uint64], t Translate) {
	p := theme.Of(c)
	item, openTab, projName := row.item, row.tab, row.project
	blocked := func() bool { return item.Unavailable || disabled() }
	hostLabel, multiHost, schedSummary := row.host, row.multiHost, row.schedule
	timeLine := ui.NewMemo(func() string {
		changes.Get()
		return taskCardTimeText(item, ctrl.now().UnixMilli(), ctrl.loc, t)
	})
	card := kit.CardSurface(c,
		ui.Row().Key("task-card-"+item.Task.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12), style.Padding(12, 16), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Border), style.Align(style.Center)))
	if openTab != "" {
		card.Style(style.BorderColor(p.Ring))
	}
	card.Children(func() {
		// Left summary: Name + schedule summary + project/host metadata.
		// The name with its schedule (and host, among several) as tags after
		// it, over the project.
		ui.Column().Key("summary").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
			ui.Row().Key("title").Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0)).Children(func() {
				ui.Text(item.Task.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.SurfaceForeground))
				tags := []string{schedSummary}
				if multiHost {
					tags = append(tags, hostLabel)
				}
				kit.Tags(c, tags...).Style(style.Shrink(0))
			})
			if ctrl.projectsEnabled || item.Task.Project != nil {
				ui.Row().Key("project").Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0)).Children(func() {
					ui.Icon(icons.Folder).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.Shrink(0))
					ui.Text(projName).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
				})
			}
		})

		// Status & next/running time.
		ui.Row().Key("status").Style(style.Shrink(0), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Show(func() bool { return timeLine.Get() != "" }, func() {
				ui.Text(timeLine.Get).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
			})
			renderTaskStatusBadge(c, item, t)
		})

		// Enabled switch.
		enabled := item.Task.Enabled
		value := draftSignal(&enabled, func() {
			ctrl.toggleEnabled(item, enabled)
		})
		// A failed mutation can publish the original value without replacing the row.
		ui.Watch(changes.Get, func(_, _ uint64) { enabled = item.Task.Enabled; value.Set(enabled) })
		ui.Switch(value, "").Key("enabled").Label(t("scheduled_tasks_enabled") + ": " + item.Task.Name).Disabled(blocked)

		// 5 actions: Run now, Details, Records, Edit, Delete.
		ui.Row().Key("actions").Style(style.Shrink(0), style.Gap(4), style.Align(style.Center)).Children(func() {
			kit.Action(c, icons.PlayNav, t("scheduled_tasks_run"), false).Disabled(blocked).Style(style.Disabled(style.Opacity(0.5))).Key("run").OnClick(func() {
				ctrl.runNow(item)
			})
			kit.IconButton(c, icons.Info, t("scheduled_tasks_details"), 28, openTab == "details").Key("details").OnClick(func() {
				ctrl.inspect(item, "details")
			})
			kit.IconButton(c, icons.ClockNav, t("scheduled_tasks_records"), 28, openTab == "records").Key("records").OnClick(func() {
				ctrl.inspect(item, "records")
			})
			kit.Action(c, icons.EditNav, t("scheduled_tasks_edit"), false).Disabled(blocked).Style(style.Disabled(style.Opacity(0.5))).Key("edit").OnClick(func() {
				itemCopy := item
				ctrl.openEditor(&itemCopy)
			})
			kit.Action(c, icons.TrashNav, t("scheduled_tasks_remove"), false).Disabled(blocked).Style(style.Disabled(style.Opacity(0.5))).Key("delete").OnClick(func() {
				ctrl.requestDelete(item)
			})
		})
	})
}

func taskCardTimeText(item TaskItem, nowMs int64, loc *time.Location, t Translate) string {
	if mins, ok := ElapsedMinutes(item, nowMs); ok {
		return t("scheduled_tasks_running_for", "minutes", mins)
	}
	if item.Task.Enabled && item.NextMs != nil {
		return FormatWhen(*item.NextMs, nowMs, loc, t)
	}
	return ""
}

func renderTaskStatusBadge(c *ui.Context, item TaskItem, t Translate) {
	p := theme.Of(c)
	badge := TaskStatus(item)
	label := t(badge.LabelKey)
	if badge.Outline {
		ui.Text(label).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true), style.Padding(1, 6), style.Radius(999), style.BorderWidth(1), style.BorderColor(p.Border), style.TextColor(p.MutedForeground))
		return
	}
	kit.Badge(c, label, badge.Tone)
}

func (ctrl *controller) renderEditorDialog(c *ui.Context, t Translate, changes *ui.Signal[uint64]) {
	ctrl.mu.Lock()
	ed := ctrl.editor
	busy := ctrl.busy
	hasPending := ctrl.pending != nil
	ctrl.mu.Unlock()

	if ed == nil {
		return
	}
	disabled := busy || hasPending
	title := t("scheduled_tasks_create")
	if ed.editing {
		title = t("scheduled_tasks_edit")
	}
	size := c.Size()

	shown := ui.NewSignal(true)
	ui.Watch(shown.Get, func(on, _ bool) {
		if !on {
			if busy {
				shown.Set(true)
			} else {
				ctrl.closeEditor()
			}
		}
	})
	contents := func() {
		kit.DialogHeader(c, title)

		ui.ScrollView().Key("editor-scroll").Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return max(size.Get().Height*.65, 280) })).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Style(style.PaddingEnd(4)).Children(func() {
				// 1. Name
				kit.Field(c, "field-name", t("scheduled_tasks_name"), "", func() {
					ui.TextInput(draftSignal(&ed.name)).Key("input").Label(t("scheduled_tasks_name")).
						Placeholder(t("scheduled_tasks_name_placeholder")).Style(style.Width(style.Fill)).Disabled(disabled)
				})

				// 2. Prompt
				kit.Field(c, "field-prompt", t("scheduled_tasks_prompt"), "", func() {
					ui.TextArea(draftSignal(&ed.prompt)).Key("input").Label(t("scheduled_tasks_prompt")).
						Placeholder(t("scheduled_tasks_prompt_placeholder")).Style(style.Width(style.Fill), style.MinHeight(84), style.MaxHeight(160)).Disabled(disabled)
				})

				// Controller reloads replace only directory-dependent options, never text inputs.
				options := ui.NewSignal(uint64(0))
				refresh := func() { options.Set(options.Peek() + 1) }
				hosts := ui.NewMemoFunc(func() []viewapi.NodeInfo {
					changes.Get()
					ctrl.mu.Lock()
					defer ctrl.mu.Unlock()
					return slices.Clone(ctrl.nodes)
				}, sameProjection[[]viewapi.NodeInfo])
				ui.Dynamic(func() {
					nodes := hosts.Get()
					// 3. Execution host (locked on edit)
					kit.Field(c, "field-host", t("scheduled_tasks_execution_host"), "", func() {
						hostOpts := make([]kit.SelectOption, 0, len(nodes)+1)
						selectedHost := ed.executionNode.String()
						foundHost := false
						for _, n := range nodes {
							id := n.ID.String()
							label := n.Label
							if label == "" {
								ctrl.mu.Lock()
								label = ctrl.nodeLabelLocked(n.ID)
								ctrl.mu.Unlock()
							}
							if !n.Connected {
								label += " (" + t("scheduled_tasks_execution_unavailable") + ")"
							}
							if id == selectedHost {
								foundHost = true
							}
							hostOpts = append(hostOpts, kit.SelectOption{Value: id, Label: label, Disabled: !n.Connected})
						}
						if !foundHost {
							label := t("scheduled_tasks_execution_unavailable")
							if ed.executionNode != (protocol.NodeID{}) {
								ctrl.mu.Lock()
								hostName := ctrl.nodeLabelLocked(ed.executionNode)
								ctrl.mu.Unlock()
								if hostName != "" {
									label = hostName + " (" + label + ")"
								}
							}
							hostOpts = append(hostOpts, kit.SelectOption{Value: selectedHost, Label: label, Disabled: true})
						}
						el := kit.SelectField(c, "task-editor-host", draftSignal(&selectedHost, func() {
							if ed.editing {
								return
							}
							for _, n := range nodes {
								if n.ID.String() == selectedHost && n.Connected {
									ctrl.mu.Lock()
									ed.executionNode = n.ID
									ed.project = nil
									ed.worktree = nil
									ed.config = nil
									ed.team = nil
									ed.models = map[protocol.RoleID]protocol.RoleModel{}
									ed.modelID = ""
									ed.effort = ""
									ctrl.mu.Unlock()
									break
								}
							}
							refresh()
						}), kit.SelectProps{
							Label:    t("scheduled_tasks_execution_host"),
							Options:  hostOpts,
							Disabled: disabled || ed.editing,
						}).Key("select")
						el.Style(style.Width(style.Fill))
					})

				})
				timing := ui.NewSignal(uint64(0))
				// 4. Schedule (Once / Repeat / Weekly)
				kit.Field(c, "field-schedule", t("scheduled_tasks_schedule"), "", func() {
					kinds := []string{"once", "every", "weekly"}
					idx := max(slices.Index(kinds, ed.timingKind), 0)
					labels := []string{t("scheduled_tasks_once"), t("scheduled_tasks_every"), t("scheduled_tasks_weekly")}
					kit.Segmented(c, "timing-kind", draftSignal(&idx, func() {
						ed.timingKind = kinds[idx]
						timing.Set(timing.Peek() + 1)
					}), labels, kit.SegmentedProps{Block: true, Disabled: disabled}).
						Label(t("scheduled_tasks_schedule"))
				})

				ui.Dynamic(func() {
					timing.Get()
					if ed.timingKind == "weekly" {
						p := theme.Of(c)
						kit.Field(c, "field-weekdays", t("scheduled_tasks_weekdays"), "", func() {
							ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
								for day := uint8(1); day <= 7; day++ {
									day := day
									active := slices.Contains(ed.weekdays, day)
									label := t(fmt.Sprintf("scheduled_tasks_weekday_%d", day))
									b := ui.ButtonBase().Key(day).Label(label).AccessSelected(active).Disabled(disabled).Style(style.Height(30), style.PaddingX(10), style.Radius(p.Radius), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer))
									if active {
										b.Style(style.Background(p.ButtonPrimary), style.BorderWidth(1), style.BorderColor(style.Transparent), style.TextColor(p.OnPrimary))
									} else {
										b.Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Surface), style.TextColor(p.Foreground))
									}
									b.Children(func() {
										ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
									}).OnClick(func() {
										defer timing.Set(timing.Peek() + 1)
										if active {
											ed.weekdays = slices.DeleteFunc(ed.weekdays, func(v uint8) bool { return v == day })
										} else {
											ed.weekdays = append(ed.weekdays, day)
											slices.Sort(ed.weekdays)
										}
									})
								}
							})
						})
						ui.Row().Key("weekly-fields").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
							ui.Column().Style(style.Width(140)).Children(func() {
								kit.Field(c, "field-walltime", t("scheduled_tasks_local_time"), "", func() {
									ui.TextInput(draftSignal(&ed.wallTime)).Key("input").Label(t("scheduled_tasks_local_time")).
										Placeholder(t("scheduled_tasks_time_placeholder")).Style(style.Width(style.Fill)).Disabled(disabled)
								})
							})
							ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
								kit.Field(c, "field-timezone", t("scheduled_tasks_timezone"), "", func() {
									ui.TextInput(draftSignal(&ed.timezone)).Key("input").Label(t("scheduled_tasks_timezone")).
										Placeholder(t("scheduled_tasks_timezone_placeholder")).Style(style.Width(style.Fill)).Disabled(disabled)
								})
							})
						})
					} else {
						kit.Field(c, "field-time", t("scheduled_tasks_time"), "", func() {
							ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
								ui.DateInput(draftSignal(&ed.startDate)).Key("date").Style(style.Grow(1), style.MinWidth(0)).Disabled(disabled)
								ui.TimeInput(draftSignal(&ed.startTime)).Key("time").Label(t("scheduled_tasks_time")).Style(style.Width(136)).Disabled(disabled)
							})
						})
						if ed.timingKind == "every" {
							kit.Field(c, "field-interval", t("scheduled_tasks_interval"), "", func() {
								ui.TextInput(draftSignal(&ed.intervalSec)).Key("input").Label(t("scheduled_tasks_interval")).
									Placeholder(t("scheduled_tasks_interval_placeholder")).Style(style.Width(style.Fill)).Disabled(disabled)
							})
						}
					}
				})
				type directory struct {
					projects  []projectOption
					worktrees []worktreeOption
					teams     []protocol.TeamProfile
					models    []kit.ModelOption
					lead      *protocol.RoleModel
				}
				choices := ui.NewMemoFunc(func() directory {
					changes.Get()
					options.Get()
					ctrl.mu.Lock()
					defer ctrl.mu.Unlock()
					return directory{slices.Clone(ctrl.projects), slices.Clone(ctrl.worktrees), slices.Clone(ctrl.teamsBy[ed.executionNode]), ctrl.modelOptionsLocked(ed.executionNode), ctrl.fixedLeadModelLocked(ed)}
				}, sameProjection[directory])
				ui.Dynamic(func() {
					options.Get()
					d := choices.Get()
					projects, worktrees, teams, modelOpts, fixedLead := d.projects, d.worktrees, d.teams, d.models, d.lead
					// 5. Project
					if ctrl.projectsEnabled || ed.project != nil {
						kit.Field(c, "field-project", t("scheduled_tasks_project"), "", func() {
							projOpts := []kit.SelectOption{{Value: "none", Label: t("scheduled_tasks_no_project")}}
							selectedProj := "none"
							if ed.project != nil {
								selectedProj = ed.project.String()
							}
							foundProj := selectedProj == "none"
							for _, pr := range projects {
								if pr.Node != ed.executionNode {
									continue
								}
								id := pr.Project.ID.String()
								if id == selectedProj {
									foundProj = true
								}
								projOpts = append(projOpts, kit.SelectOption{Value: id, Label: pr.Project.Name})
							}
							if !foundProj {
								projOpts = append(projOpts, kit.SelectOption{Value: selectedProj, Label: t("scheduled_tasks_unavailable")})
							}
							el := kit.SelectField(c, "task-editor-project", draftSignal(&selectedProj, func() {
								if selectedProj == "none" {
									ed.project = nil
									ed.worktree = nil
								} else if parsed, err := protocol.ParseProjectID(selectedProj); err == nil {
									ed.project = &parsed
									ed.worktree = nil
								}
								refresh()
							}), kit.SelectProps{
								Label:       t("scheduled_tasks_project"),
								Placeholder: t("scheduled_tasks_project_placeholder"),
								Options:     projOpts,
								Disabled:    disabled,
							}).Key("select")
							el.Style(style.Width(style.Fill))
						})
					}

					// 6. Worktree (when project selected)
					if ed.project != nil {
						kit.Field(c, "field-worktree", t("scheduled_tasks_worktree"), "", func() {
							wtOpts := []kit.SelectOption{{Value: "main", Label: t("scheduled_tasks_main_worktree")}}
							selectedWT := "main"
							if ed.worktree != nil {
								selectedWT = ed.worktree.String()
							}
							foundWT := selectedWT == "main"
							for _, wt := range worktrees {
								if wt.Node != ed.executionNode || wt.Worktree.Project == nil || *wt.Worktree.Project != *ed.project {
									continue
								}
								id := wt.Worktree.ID.String()
								if id == selectedWT {
									foundWT = true
								}
								wtOpts = append(wtOpts, kit.SelectOption{Value: id, Label: wt.Worktree.Path})
							}
							if !foundWT {
								wtOpts = append(wtOpts, kit.SelectOption{Value: selectedWT, Label: t("scheduled_tasks_unavailable")})
							}
							el := kit.SelectField(c, "task-editor-worktree", draftSignal(&selectedWT, func() {
								if selectedWT == "main" {
									ed.worktree = nil
								} else if parsed, err := protocol.ParseWorktreeID(selectedWT); err == nil {
									ed.worktree = &parsed
								}
							}), kit.SelectProps{
								Label:       t("scheduled_tasks_worktree"),
								Placeholder: t("scheduled_tasks_worktree_placeholder"),
								Options:     wtOpts,
								Disabled:    disabled,
							}).Key("select")
							el.Style(style.Width(style.Fill))
						})
					}

					// 7. Execution (Model / Team)
					kit.Field(c, "field-execution", t("scheduled_tasks_execution"), "", func() {
						execModes := []protocol.ConversationExecution{protocol.ConversationExecutionModel, protocol.ConversationExecutionTeam}
						idx := max(slices.Index(execModes, ed.execution), 0)
						labels := []string{t("scheduled_tasks_model"), t("scheduled_tasks_team")}
						kit.Segmented(c, "execution-mode", draftSignal(&idx, func() {
							ctrl.mu.Lock()
							ed.execution = execModes[idx]
							ed.team = nil
							ed.models = map[protocol.RoleID]protocol.RoleModel{}
							ctrl.syncEditorLeadModelLocked(ed)
							ctrl.mu.Unlock()
							refresh()
						}), labels, kit.SegmentedProps{Block: true, Disabled: disabled}).
							Label(t("scheduled_tasks_execution"))
					})

					// 8. Team (when Execution == Team)
					if ed.execution == protocol.ConversationExecutionTeam {
						kit.Field(c, "field-team", t("scheduled_tasks_team"), "", func() {
							teamOpts := []kit.SelectOption{{Value: "default", Label: t("scheduled_tasks_default_team")}}
							selectedTeam := "default"
							if ed.team != nil {
								selectedTeam = ed.team.ID.String()
							}
							foundTeam := selectedTeam == "default"
							for _, tm := range teams {
								id := tm.ID.String()
								if id == selectedTeam {
									foundTeam = true
								}
								teamOpts = append(teamOpts, kit.SelectOption{Value: id, Label: tm.Name})
							}
							if !foundTeam {
								teamOpts = append(teamOpts, kit.SelectOption{Value: selectedTeam, Label: t("scheduled_tasks_unavailable")})
							}
							el := kit.SelectField(c, "task-editor-team", draftSignal(&selectedTeam, func() {
								ctrl.mu.Lock()
								if selectedTeam == "default" {
									ed.team = nil
								} else if parsed, err := protocol.ParseTeamID(selectedTeam); err == nil {
									ed.team = &protocol.TeamSelection{ID: parsed, Revision: nil}
								}
								ed.models = map[protocol.RoleID]protocol.RoleModel{}
								ctrl.syncEditorLeadModelLocked(ed)
								ctrl.mu.Unlock()
								refresh()
							}), kit.SelectProps{
								Label:       t("scheduled_tasks_team"),
								Placeholder: t("scheduled_tasks_team_placeholder"),
								Options:     teamOpts,
								Disabled:    disabled,
							}).Key("select")
							el.Style(style.Width(style.Fill))
						})
					}

					// 9. Model (kit.ModelSelect)
					kit.Field(c, "field-model", t("scheduled_tasks_model"), "", func() {
						chosenModel := ed.modelID
						chosenEffort := ed.effort
						storedName := ""
						if fixedLead != nil {
							chosenModel = fixedLead.Provider.String() + "/" + fixedLead.Model
							storedName = fixedLead.Model
							if fixedLead.Effort != nil {
								chosenEffort = effortString(*fixedLead.Effort)
							}
						} else if ed.config != nil {
							storedName = ed.config.Model
						}
						kit.ModelSelect(c, kit.ModelSelectProps{Placement: "scheduled-task",
							Label:       t("scheduled_tasks_model"),
							Placeholder: t("scheduled_tasks_model_placeholder"),
							Models:      modelOpts,
							Model:       chosenModel,
							Effort:      chosenEffort,
							Stored:      storedName,
							Disabled:    disabled || fixedLead != nil,
							OnChange: func(model, effort string) {
								ctrl.mu.Lock()
								defer refresh()
								ok := ctrl.selectEditorModelLocked(ed, model, effort)
								if !ok {
									ctrl.pushToastLocked(kit.Failed, "scheduled_tasks_model_failed")
								}
								ctrl.mu.Unlock()
								if !ok {
									ctrl.wake()
								}
							},
						}).Key("model-select").Style(style.Width(style.Fill))
					})
				})
			})
		})

		// Footer buttons.
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("scheduled_tasks_cancel")).Key("cancel").Disabled(busy).OnClick(ctrl.closeEditor)
			saveLabel := t("scheduled_tasks_save")
			if hasPending {
				saveLabel = t("scheduled_tasks_retry")
			}
			kit.PrimaryBusy(c, saveLabel, false, busy).Key("save").OnClick(ctrl.saveEditor)
		})
	}
	kit.Dialog(c, shown, func(panel ui.Element) {
		panel.Style(style.Width(func() float32 { return min(editorDialogWidth, max(size.Get().Width-48, 280)) })).Label(title)
		ui.Dynamic(contents)
	})
}

func (ctrl *controller) renderDeleteConfirm(c *ui.Context, t Translate, deleting *TaskItem) {
	kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
		return kit.Confirmation{
			Title:       t("scheduled_tasks_delete_title"),
			Message:     t("scheduled_tasks_delete_message", "name", deleting.Task.Name),
			Buttons:     []string{t("scheduled_tasks_cancel"), t("scheduled_tasks_remove")},
			Default:     0,
			Cancel:      0,
			Destructive: []int{1},
		}
	}, func(answer int) {
		if answer == 1 {
			ctrl.confirmDelete()
		} else {
			ctrl.mu.Lock()
			if ctrl.deleting == deleting {
				ctrl.deleting = nil
			}
			ctrl.mu.Unlock()
			ctrl.wake()
		}
	})
}

// draftSignal belongs to the input's scope. Mounting a field never commits a change.
func draftSignal[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(next, _ T) {
		if *field == next {
			return
		}
		*field = next
		for _, fn := range changed {
			fn()
		}
	})
	return value
}
