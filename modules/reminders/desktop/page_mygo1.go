//go:build mygo1

package remindersdesktop

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const editorDialogWidth = 480

func (ctrl *controller) render(c *ui.Context, changes *ui.Signal[uint64]) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	ui.Dynamic(func() { changes.Get(); ctrl.renderList(c) })
	// List refreshes and history notifications must not replace a focused editor.
	type editorKey struct {
		editor        *editorState
		busy, pending bool
	}
	ui.DynamicOn(func() editorKey {
		changes.Get()
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return editorKey{ctrl.editor, ctrl.busy, ctrl.pending != nil}
	}, func(key editorKey) {
		if key.editor == nil {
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

func (ctrl *controller) renderList(c *ui.Context) {
	ctrl.flushToasts(c)
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	p := theme.Of(c)

	ctrl.mu.Lock()
	loaded := ctrl.loaded
	loading := ctrl.loading
	busy := ctrl.busy
	pending := ctrl.pending
	projFilter := ctrl.projFilter
	showCompleted := ctrl.showCompleted
	items := slices.Clone(ctrl.items)
	projects := slices.Clone(ctrl.projects)
	var panelID, panelTab string
	if ctrl.panel != nil {
		panelID, panelTab = ctrl.panel.reminderID, ctrl.panel.tab
	}
	hasEditor := ctrl.editor != nil
	hasDelete := ctrl.deleting != nil
	ctrl.mu.Unlock()

	nowMs := ctrl.now().UnixMilli()
	disabled := busy || pending != nil

	filtered := make([]ReminderItem, 0, len(items))
	for _, it := range items {
		if !ctrl.projectsEnabled {
			filtered = append(filtered, it)
			continue
		}
		switch projFilter {
		case "all":
			filtered = append(filtered, it)
		case "none":
			if it.Reminder.Project == nil {
				filtered = append(filtered, it)
			}
		default:
			if it.Reminder.Project != nil && it.Reminder.Project.String() == projFilter {
				filtered = append(filtered, it)
			}
		}
	}
	ordered := SortReminders(filtered)
	var openItems, doneItems []ReminderItem
	for _, it := range ordered {
		if it.Reminder.Completed {
			doneItems = append(doneItems, it)
		} else {
			openItems = append(openItems, it)
		}
	}

	kit.Page(c, "reminders-page", t("reminders_page_title"), t("reminders_description"), func() {
		// Toolbar: optional Project filter + New reminder button.
		toolbarJustify := style.End
		if ctrl.projectsEnabled {
			toolbarJustify = style.SpaceBetween
		}
		ui.Row().Key("toolbar").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Justify(toolbarJustify), style.Gap(12)).Children(func() {
			if ctrl.projectsEnabled {
				filterOpts := ctrl.projectFilterOptions(projects, items, t)
				selectedFilter := projFilter
				el := kit.SelectField(c, "reminders-project-filter", draftSignal(&selectedFilter, func() {
					ctrl.mu.Lock()
					ctrl.projFilter = selectedFilter
					ctrl.mu.Unlock()
					ctrl.wake()
				}), kit.SelectProps{
					Label:       t("reminders_project"),
					Placeholder: t("reminders_all_projects"),
					Options:     filterOpts,
				}).Key("project-filter")
				el.Style(style.Width(200), style.MaxWidth(style.Percent(100)))

			}
			kit.Primary(c, t("reminders_create"), disabled).Key("create").Children(func() {
				ui.Text(t("reminders_create")).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			}).OnClick(func() {
				ctrl.openEditor(nil)
			})
		})

		// Uncertain durable mutation recovery banner.
		if !hasEditor && !hasDelete && pending != nil {
			msgKey := pending.errorKey
			if msgKey == "" {
				msgKey = "reminders_unknown"
			}
			kit.Alert(c, "pending-banner", kit.Caution, t(msgKey), func() {
				ui.Row().Style(style.Shrink(0), style.Gap(8)).Children(func() {
					kit.SecondaryBusy(c, t("reminders_retry"), busy).Key("retry").OnClick(ctrl.retryPending)
					kit.Secondary(c, t("reminders_cancel")).Key("cancel").Disabled(busy).OnClick(ctrl.dismissPending)
				})
			})
		}

		if !loaded && loading {
			kit.Card(c, func() {
				ui.Row().Style(style.Width(style.Fill), style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					kit.Loader(c, 24)
				})
			})
			return
		}

		// Open list (hidden when only completed reminders exist).
		if len(openItems) > 0 || len(doneItems) == 0 {
			if len(openItems) == 0 {
				kit.Result(c, kit.ResultProps{
					Icon:  icons.Bell,
					Title: t("reminders_empty"),
					Card:  true,
				})
			} else {
				ui.Column().Key("open-list").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					for _, item := range openItems {
						ctrl.renderReminderRow(c, item, nowMs, disabled, panelID, panelTab, t)
					}
				})
			}
		}

		// Collapsible Completed (N) section.
		if len(doneItems) > 0 {
			ui.Column().Key("completed-section").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				chev := icons.ChevronRight
				if showCompleted {
					chev = icons.ChevronDown
				}
				label := t("reminders_completed") + " " + strconv.Itoa(len(doneItems))
				kit.Ghost(c, label, false).Key("completed-toggle").Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.AlignSelf(style.Start)).Children(func() {
					ui.Icon(chev).Style(style.FontSize(14), style.TextColor(p.MutedForeground))
					ui.Text(t("reminders_completed")).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
					kit.Tag(c, strconv.Itoa(len(doneItems)))
				}).OnClick(func() {
					ctrl.mu.Lock()
					ctrl.showCompleted = !ctrl.showCompleted
					ctrl.mu.Unlock()
					ctrl.wake()
				})
				if showCompleted {
					ui.Column().Key("done-list").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
						for _, item := range doneItems {
							ctrl.renderReminderRow(c, item, nowMs, disabled, panelID, panelTab, t)
						}
					})
				}
			})
		}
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

func (ctrl *controller) renderReminderRow(c *ui.Context, item ReminderItem, nowMs int64, globalDisabled bool, panelID, panelTab string, t Translate) {
	p := theme.Of(c)
	rowDisabled := globalDisabled || item.Unavailable
	openTab := ""
	if panelID == item.Reminder.ID {
		openTab = panelTab
	}
	late := IsOverdue(item.Reminder, nowMs)

	ctrl.mu.Lock()
	projName := ctrl.projectNameLocked(item.Reminder.Project, t)
	ctrl.mu.Unlock()

	card := kit.CardSurface(c,
		ui.Row().Key("reminder-row-"+item.Reminder.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12), style.Padding(12, 16), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Border), style.Align(style.Center)))
	if openTab != "" {
		card.Style(style.BorderColor(p.Ring))
	}
	card.Children(func() {
		// Completion checkbox.
		completed := item.Reminder.Completed
		ui.Checkbox(draftSignal(&completed, func() {
			ctrl.toggleCompleted(item, completed)
		}), "").Key("complete").Label(t("reminders_complete") + ": " + item.Reminder.Title).Disabled(rowDisabled)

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
			timeText := t("reminders_no_time")
			if item.Unavailable {
				timeText = t("reminders_execution_unavailable")
			} else if item.Reminder.DueMs != nil {
				timeText = FormatWhen(*item.Reminder.DueMs, nowMs, ctrl.loc, t)
			}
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
			kit.Action(c, icons.EditNav, t("reminders_edit"), rowDisabled).Key("edit").OnClick(func() {
				cp := item
				ctrl.openEditor(&cp)
			})
			kit.Action(c, icons.TrashNav, t("reminders_remove"), rowDisabled).Key("delete").OnClick(func() {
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
	kit.Dialog(c, shown, func(panel ui.Element) {
		panel.Style(style.Width(func() float32 { return min(editorDialogWidth, max(size.Get().Width-48, 280)) })).Label(title)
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
			ui.Dynamic(func() {
				changes.Get()
				ctrl.mu.Lock()
				nodes := slices.Clone(ctrl.nodes)
				projects := slices.Clone(ctrl.projects)
				ctrl.mu.Unlock()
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
									for _, pr := range projects {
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
				changes.Get()
				options.Get()
				ctrl.mu.Lock()
				projects := slices.Clone(ctrl.projects)
				ctrl.mu.Unlock()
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
