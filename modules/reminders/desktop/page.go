package remindersdesktop

import (
	"reflect"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const editorDialogWidth = 480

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
	ui.DynamicOn(func() *ReminderItem {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.deleting
	}, func(deleting *ReminderItem) {
		if deleting != nil {
			ctrl.renderDeleteConfirm(c, t, deleting)
		}
	})
}

func sameProjection[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

type reminderRow struct {
	item         ReminderItem
	tab, project string
	late         bool
	timeText     string
}

type projectFilter struct {
	selected string
	options  []kit.SelectOption
}

type recoveryBanner struct {
	visible, busy bool
	message       string
}

type reminderList struct {
	ids               []string
	rows              map[string]reminderRow
	loading, disabled bool
	filter            projectFilter
	recovery          recoveryBanner
	done              []string
	showCompleted     bool
}

// Read a consistent controller snapshot. The toolbar, membership and
// individual cards below each follow just the values they display.
func (ctrl *controller) listState(t Translate, nowMs int64) reminderList {
	ctrl.mu.Lock()
	defer ctrl.mu.Unlock()
	state := reminderList{
		loading:  !ctrl.loaded && ctrl.loading,
		disabled: ctrl.busy || ctrl.pending != nil,
		rows:     make(map[string]reminderRow, len(ctrl.items)),
	}
	state.showCompleted = ctrl.showCompleted
	if ctrl.projectsEnabled {
		state.filter = projectFilter{ctrl.projFilter, ctrl.projectFilterOptions(ctrl.projects, ctrl.items, t)}
	}
	if ctrl.editor == nil && ctrl.deleting == nil && ctrl.pending != nil {
		state.recovery = recoveryBanner{true, ctrl.busy, ctrl.pending.errorKey}
	}
	for _, item := range SortReminders(ctrl.items) {
		project := item.Reminder.Project
		if ctrl.projectsEnabled && ctrl.projFilter != "all" {
			if project == nil && ctrl.projFilter != "none" || project != nil && project.String() != ctrl.projFilter {
				continue
			}
		}
		id := item.Reminder.ID
		row := reminderRow{item: item, project: ctrl.projectNameLocked(project, t)}
		if ctrl.panel != nil && ctrl.panel.reminderID == id {
			row.tab = ctrl.panel.tab
		}

		row.late = IsOverdue(item.Reminder, nowMs)
		row.timeText = t("reminders_no_time")
		if item.Unavailable {
			row.timeText = t("reminders_execution_unavailable")
		} else if item.Reminder.DueMs != nil {
			row.timeText = FormatWhen(*item.Reminder.DueMs, nowMs, ctrl.loc, t)
		}
		if item.Reminder.Completed {
			state.done = append(state.done, id)
		} else {
			state.ids = append(state.ids, id)
		}

		state.rows[id] = row
	}
	return state
}

func (ctrl *controller) renderList(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	state := ui.NewMemoFunc(func() reminderList {
		changes.Get()
		return ctrl.listState(t, ctrl.now().UnixMilli())
	}, nil)
	disabled := ui.NewMemo(func() bool { return state.Get().disabled })
	recovery := ui.NewMemo(func() recoveryBanner { return state.Get().recovery })
	filter := ui.NewMemoFunc(func() projectFilter { return state.Get().filter }, sameProjection[projectFilter])
	ids := ui.NewMemoFunc(func() []string { return state.Get().ids }, slices.Equal[[]string])
	rows := func(order func() []string) {
		ui.For(order, func(id string) string { return id }, func(id string) {
			data := ui.NewMemoFunc(func() reminderRow { return state.Get().rows[id] }, sameProjection[reminderRow])
			ui.Dynamic(func() {
				if row := data.Get(); row.item.Reminder.ID == id {
					ctrl.renderReminderRow(c, row, disabled.Get, changes, t)
				}
			})
		})
	}
	done := ui.NewMemoFunc(func() []string { return state.Get().done }, slices.Equal[[]string])
	loading := ui.NewMemo(func() bool { return state.Get().loading })
	type disclosure struct {
		count int
		show  bool
	}
	completed := ui.NewMemo(func() disclosure { return disclosure{len(done.Get()), state.Get().showCompleted} })
	kit.Page(c, "reminders-page", t("reminders_page_title"), t("reminders_description"), func() {
		// Toolbar: optional Project filter + New reminder button.
		toolbarJustify := style.End
		if ctrl.projectsEnabled {
			toolbarJustify = style.SpaceBetween
		}
		ui.Row().Key("toolbar").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Justify(toolbarJustify), style.Gap(12)).Children(func() {
			if ctrl.projectsEnabled {
				ui.Dynamic(func() {
					f := filter.Get()
					selectedFilter := f.selected
					el := kit.SelectField(c, "reminders-project-filter", draftSignal(&selectedFilter, func() {
						ctrl.mu.Lock()
						ctrl.projFilter = selectedFilter
						ctrl.mu.Unlock()
						ctrl.wake()
					}), kit.SelectProps{
						Label:       t("reminders_project"),
						Placeholder: t("reminders_all_projects"),
						Options:     f.options,
					}).Key("project-filter")
					el.Style(style.Width(200), style.MaxWidth(style.Percent(100)))
				})
			}
			kit.Primary(c, t("reminders_create"), false).Disabled(disabled.Get).Key("create").Children(func() {
				ui.Text(t("reminders_create")).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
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
				msgKey = "reminders_unknown"
			}
			kit.Alert(c, "pending-banner", kit.Caution, t(msgKey), func() {
				ui.Row().Style(style.Shrink(0), style.Gap(8)).Children(func() {
					kit.SecondaryBusy(c, t("reminders_retry"), busy).Key("retry").OnClick(ctrl.retryPending)
					kit.Secondary(c, t("reminders_cancel")).Key("cancel").Disabled(busy).OnClick(ctrl.dismissPending)
				})
			})
		})

		ui.Dynamic(func() {
			if loading.Get() {
				kit.Card(c, func() {
					ui.Row().Style(style.Width(style.Fill), style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						kit.Loader(c, 24)
					})
				})
				return
			}
			// Open list (hidden when only completed reminders exist).
			emptyTitle := t("reminders_empty")
			ui.Show(func() bool { return len(ids.Get())+len(done.Get()) == 0 }, func() {
				kit.Result(c, kit.ResultProps{
					Icon:  icons.Bell,
					Title: emptyTitle,
					Card:  true,
				})
			})
			ui.Show(func() bool { return len(ids.Get()) > 0 }, func() {
				ui.Column().Key("open-list").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					rows(ids.Get)
				})
			})
			// Collapsible Completed (N) section.
			ui.Show(func() bool { return len(done.Get()) > 0 }, func() {
				ui.Column().Key("completed-section").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					ui.Dynamic(func() {
						p := theme.Of(c)
						value := completed.Get()
						showCompleted := value.show
						chev := icons.ChevronRight
						if showCompleted {
							chev = icons.ChevronDown
						}
						label := t("reminders_completed") + " " + strconv.Itoa(value.count)
						kit.Ghost(c, label, false).Key("completed-toggle").Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.AlignSelf(style.Start)).Children(func() {
							ui.Icon(chev).Style(style.FontSize(14), style.TextColor(p.MutedForeground))
							ui.Text(t("reminders_completed")).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
							kit.Tag(c, strconv.Itoa(value.count))
						}).OnClick(func() {
							ctrl.mu.Lock()
							ctrl.showCompleted = !ctrl.showCompleted
							ctrl.mu.Unlock()
							ctrl.wake()
						})
					})
					ui.Show(func() bool { return completed.Get().show }, func() {
						ui.Column().Key("done-list").Style(style.Width(style.Fill), style.Gap(10)).Children(func() { rows(done.Get) })
					})
				})
			})
		})
	})
}

func (ctrl *controller) projectFilterOptions(projects []projectOption, items []ReminderItem, t Translate) []kit.SelectOption {
	opts := []kit.SelectOption{
		{Value: "all", Label: t("reminders_all_projects")},
		{Value: "none", Label: t("reminders_no_project")},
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
		if it.Reminder.Project == nil {
			continue
		}
		id := it.Reminder.Project.String()
		if seen[id] {
			continue
		}
		seen[id] = true
		opts = append(opts, kit.SelectOption{Value: id, Label: t("reminders_unavailable_project")})
	}
	return opts
}

func (ctrl *controller) renderReminderRow(c *ui.Context, row reminderRow, disabled func() bool, changes *ui.Signal[uint64], t Translate) {
	p := theme.Of(c)
	item, openTab, projName := row.item, row.tab, row.project
	blocked := func() bool { return item.Unavailable || disabled() }
	late, timeText := row.late, row.timeText
	card := kit.CardSurface(c,
		ui.Row().Key("reminder-row-"+item.Reminder.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12), style.Padding(12, 16), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Border), style.Align(style.Center)))
	if openTab != "" {
		card.Style(style.BorderColor(p.Ring))
	}
	card.Children(func() {
		// Completion checkbox.
		completed := item.Reminder.Completed
		value := draftSignal(&completed, func() {
			ctrl.toggleCompleted(item, completed)
		})
		// A failed mutation can publish the original value without replacing the row.
		ui.Watch(changes.Get, func(_, _ uint64) { completed = item.Reminder.Completed; value.Set(completed) })
		ui.Checkbox(value, "").Key("complete").Label(t("reminders_complete") + ": " + item.Reminder.Title).Disabled(blocked)

		// Title (strikethrough when completed) + project subtitle.
		ui.Column().Key("summary").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			titleEl := ui.Text(item.Reminder.Title).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			if item.Reminder.Completed {
				titleEl.Style(style.Strikethrough(true), style.TextColor(p.MutedForeground))
			} else {
				titleEl.Style(style.TextColor(p.SurfaceForeground))
			}
			if ctrl.projectsEnabled || item.Reminder.Project != nil {
				ui.Row().Key("project").Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0)).Children(func() {
					ui.Icon(icons.Folder).Style(style.FontSize(12), style.TextColor(p.MutedForeground), style.Shrink(0))
					ui.Text(projName).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
				})
			}
		})

		// Time / Overdue tag.
		ui.Row().Key("time").Style(style.Shrink(0), style.Align(style.Center), style.Gap(8)).Children(func() {
			timeCol := p.MutedForeground
			if late {
				timeCol = p.Danger
			}
			ui.Text(timeText).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(timeCol))
			if late {
				kit.Badge(c, t("reminders_overdue"), kit.Negative)
			}
		})

		// 4 actions: Details, Records, Edit, Delete.
		ui.Row().Key("actions").Style(style.Shrink(0), style.Gap(4), style.Align(style.Center)).Children(func() {
			kit.IconButton(c, icons.Info, t("reminders_details"), 28, openTab == "details").Key("details").OnClick(func() {
				ctrl.inspect(item, "details")
			})
			kit.IconButton(c, icons.ClockNav, t("reminders_records"), 28, openTab == "records").Key("records").OnClick(func() {
				ctrl.inspect(item, "records")
			})
			kit.Action(c, icons.EditNav, t("reminders_edit"), false).Disabled(blocked).Style(style.Disabled(style.Opacity(0.5))).Key("edit").OnClick(func() {
				cp := item
				ctrl.openEditor(&cp)
			})
			kit.Action(c, icons.TrashNav, t("reminders_remove"), false).Disabled(blocked).Style(style.Disabled(style.Opacity(0.5))).Key("delete").OnClick(func() {
				ctrl.requestDelete(item)
			})
		})
	})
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
	title := t("reminders_create")
	if ed.editing {
		title = t("reminders_edit")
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

		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			// 1. Title
			kit.Field(c, "field-title", t("reminders_title"), "", func() {
				ui.TextInput(draftSignal(&ed.title)).Key("input").Label(t("reminders_title")).
					Placeholder(t("reminders_title_placeholder")).Style(style.Width(style.Fill)).Disabled(disabled)
			})

			// 2. Notes
			kit.Field(c, "field-message", t("reminders_message"), "", func() {
				ui.TextArea(draftSignal(&ed.message)).Key("input").Label(t("reminders_message")).
					Placeholder(t("reminders_message_placeholder")).Style(style.Width(style.Fill), style.MinHeight(80), style.MaxHeight(160)).Disabled(disabled)
			})

			// Controller reloads replace only directory-dependent options, never text inputs.
			options := ui.NewSignal(uint64(0))
			refresh := func() { options.Set(options.Peek() + 1) }
			choices := ui.NewMemoFunc(func() []projectOption {
				changes.Get()
				ctrl.mu.Lock()
				defer ctrl.mu.Unlock()
				return slices.Clone(ctrl.projects)
			}, sameProjection[[]projectOption])
			hosts := ui.NewMemoFunc(func() []viewapi.NodeInfo {
				changes.Get()
				ctrl.mu.Lock()
				defer ctrl.mu.Unlock()
				return slices.Clone(ctrl.nodes)
			}, sameProjection[[]viewapi.NodeInfo])
			ui.Dynamic(func() {
				nodes := hosts.Get()
				// 3. Execution host (locked on edit)
				kit.Field(c, "field-host", t("reminders_execution_host"), "", func() {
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
							label += " (" + t("reminders_execution_unavailable") + ")"
						}
						if id == selectedHost {
							foundHost = true
						}
						hostOpts = append(hostOpts, kit.SelectOption{Value: id, Label: label, Disabled: !n.Connected})
					}
					if !foundHost {
						label := t("reminders_execution_unavailable")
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
					el := kit.SelectField(c, "reminder-editor-host", draftSignal(&selectedHost, func() {
						if ed.editing {
							return
						}
						for _, n := range nodes {
							if n.ID.String() == selectedHost && n.Connected {
								ed.executionNode = n.ID
								ed.hasExecNode = true
								// Clear project if it does not belong to the newly chosen host.
								if ed.project != nil {
									belongs := false
									for _, pr := range choices.Peek() {
										if pr.Node == n.ID && pr.Project.ID == *ed.project {
											belongs = true
											break
										}
									}
									if !belongs {
										ed.project = nil
									}
								}
								break
							}
						}
						refresh()
					}), kit.SelectProps{
						Label:    t("reminders_execution_host"),
						Options:  hostOpts,
						Disabled: disabled || ed.editing,
					}).Key("select")
					el.Style(style.Width(style.Fill))
				})

			})
			ui.Dynamic(func() {
				options.Get()
				projects := choices.Get()
				// 4. Project
				if ctrl.projectsEnabled || ed.project != nil {
					kit.Field(c, "field-project", t("reminders_project"), "", func() {
						projOpts := []kit.SelectOption{{Value: "none", Label: t("reminders_no_project")}}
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
							projOpts = append(projOpts, kit.SelectOption{Value: selectedProj, Label: t("reminders_unavailable_project")})
						}
						el := kit.SelectField(c, "reminder-editor-project", draftSignal(&selectedProj, func() {
							if selectedProj == "none" {
								ed.project = nil
							} else if parsed, err := protocol.ParseProjectID(selectedProj); err == nil {
								ed.project = &parsed
							}
							refresh()
						}), kit.SelectProps{
							Label:       t("reminders_project"),
							Placeholder: t("reminders_project_placeholder"),
							Options:     projOpts,
							Disabled:    disabled,
						}).Key("select")
						el.Style(style.Width(style.Fill))
					})
				}

			})
			// 5. Remind me checkbox + DateInput/TimeInput
			timed := draftSignal(&ed.timed)
			ui.Checkbox(timed, t("reminders_timed")).Key("timed").Disabled(disabled)
			ui.Show(timed.Get, func() {
				kit.Field(c, "field-time", t("reminders_time"), "", func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
						ui.DateInput(draftSignal(&ed.dueDate)).Key("date").Style(style.Grow(1), style.MinWidth(0)).Disabled(disabled)
						ui.TimeInput(draftSignal(&ed.dueTime)).Key("time").Label(t("reminders_time")).Style(style.Width(136)).Disabled(disabled)
					})
				})
			})
		})

		// Footer.
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("reminders_cancel")).Key("cancel").Disabled(busy).OnClick(ctrl.closeEditor)
			saveLabel := t("reminders_save")
			if hasPending {
				saveLabel = t("reminders_retry")
			}
			kit.PrimaryBusy(c, saveLabel, false, busy).Key("save").OnClick(ctrl.saveEditor)
		})
	}
	kit.Dialog(c, shown, func(panel ui.Element) {
		panel.Style(style.Width(func() float32 { return min(editorDialogWidth, max(size.Get().Width-48, 280)) })).Label(title)
		ui.Dynamic(contents)
	})
}

func (ctrl *controller) renderDeleteConfirm(c *ui.Context, t Translate, deleting *ReminderItem) {
	kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
		return kit.Confirmation{
			Title:       t("reminders_delete_title"),
			Message:     t("reminders_delete_message", "title", deleting.Reminder.Title),
			Buttons:     []string{t("reminders_cancel"), t("reminders_remove")},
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
