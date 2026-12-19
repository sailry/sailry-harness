//go:build !mygo1

package projectsdesktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// renderOverview receives the current projection on each frame. The window
// owns the selection and draft until the overview is replaced.
func renderOverview(c *ui.Context, state *shell.ProjectOverview, data shell.ProjectView) {
	project := data.Project
	palette := theme.Of(c)
	ui.Scroll(c.Key("project-overview")).Grow(1).MinHeight(0).Padding(24).Children(func() {
		ui.Column(c.Key("content")).FillWidth().MaxWidth(theme.ContentWidth).Margin(16, ui.Auto).Gap(16).Children(func() {
			ui.Row(c.Key("heading")).Gap(12).Children(func() {
				ui.Text(c, project.Name).FontSize(20).SingleLine().Shrink(1).MinWidth(0)
				if project.Offline {
					badge := ui.Text(c, i18n.T(c, "resource_offline")).FontSize(kit.RowFont).TextColor(palette.MutedForeground)
					kit.Tooltip(c, badge, i18n.T(c, "resource_offline_action"))
				}
				if data.HostName != "" {
					ui.Text(c, data.HostName).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(palette.MutedForeground)
				}
			})
			repository := shell.ProjectRepository{Known: project.Branch != "", Branch: project.Branch}
			if state.Actions.Repository != nil {
				repository = state.Actions.Repository()
			}
			ui.Column(c.Key("location")).FillWidth().Gap(4).Children(func() {
				// The path and the branch each lead with a 16 DIP icon, their
				// text level with each other's.
				ui.Row(c.Key("path")).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
					ui.Icon(c, icons.Folder).FontSize(16).Shrink(0).TextColor(palette.MutedForeground)
					ui.Text(c, project.Path).FontSize(kit.RowFont).SingleLine().Shrink(1).MinWidth(0).TextColor(palette.MutedForeground)
				})
				if repository.Branch != "" && !(repository.Known && repository.Directory) {
					ui.Row(c.Key("repository")).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icons.GitBranch).FontSize(16).Shrink(0).TextColor(palette.MutedForeground)
						ui.Text(c, repository.Branch).FontSize(kit.RowFont).TextColor(palette.MutedForeground)
					})
				}
			})
			ui.Row(c.Key("actions")).Gap(8).Wrap().Children(func() {
				label := i18n.T(c, "workspace_new_session")
				kit.Primary(c.Key("new-session"), label, state.Actions.NewSession == nil).Children(func() {
					ui.Icon(c, icons.Plus).FontSize(16)
					ui.Text(c, label).FontSize(kit.RowFont)
				}).OnClick(func() { state.Actions.NewSession(project) })
				if state.Actions.NewTerminal != nil {
					projectResourceButton(c, project, "", sidebar.ProjectResourceAction{
						Label: "workspace_new_terminal", Icon: icons.Terminal,
						Open: func(project *viewmodel.Project, _ string) { state.Actions.NewTerminal(project) },
					})
				}
				for _, action := range state.Actions.ResourceActions {
					projectResourceButton(c, project, state.Actions.WorktreePath, action)
				}
				// A plain directory offers Git beside the project's other
				// actions; a repository shows its branch above them instead.
				if repository.Known && repository.Directory {
					label := i18n.T(c, "git_initialize")
					kit.SecondaryLook(c, ui.ButtonBase(c.Key("initialize")).Label(label)).
						Disabled(project.Offline || state.Pending || state.Actions.Initialize == nil).Children(func() {
						if state.Pending && state.Opening == "" && !state.Initialize {
							kit.Busy(c)
						} else {
							ui.Icon(c, icons.GitBranch).FontSize(16)
						}
						ui.Text(c, label).FontSize(kit.RowFont)
					}).OnClick(func() {
						if len(repository.Repositories) > 0 {
							state.Repositories = append([]string(nil), repository.Repositories...)
							state.Initialize = true
						} else {
							initializeGit(state)
						}
					})
				}
				if state.Actions.Controls != nil {
					state.Actions.Controls(c)
				}
			})
			projectRecordsView(c, data, state)
		})
	})
	initializeDialog(c, state)
}

func projectResourceButton(c *ui.Context, project *viewmodel.Project, path string, action sidebar.ProjectResourceAction) {
	label := i18n.T(c, action.Label)
	kit.SecondaryLook(c, ui.ButtonBase(c.Key(action.Label)).Label(label)).Disabled(project.Offline || action.Open == nil).Children(func() {
		if action.Icon != nil {
			ui.Icon(c, action.Icon).FontSize(16)
		}
		ui.Text(c, label).FontSize(kit.RowFont)
	}).OnClick(func() { action.Open(project, path) })
}

// projectRecordsView is the project's active or archived sessions, searched
// in the list Settings pages use (kit.List: the filled
// card, rows apart by hairlines, the empty state inside it).
func projectRecordsView(c *ui.Context, data shell.ProjectView, state *shell.ProjectOverview) {
	project := data.Project
	ui.Column(c.Key("project-records")).FillWidth().Gap(12).Padding(16, 0, 0, 0).Children(func() {
		previousTab := state.Tab
		ui.Row(c.Key("toolbar")).Gap(16).Wrap().Children(func() {
			tabs := []string{i18n.T(c, "workspace_sessions"), i18n.T(c, "project_archived")}
			if state.Actions.Terminals != nil {
				tabs = append(tabs, i18n.T(c, "project_terminals"))
			} else if state.Tab > 1 {
				state.Tab = 0
			}
			kit.Segmented(c, "tabs", &state.Tab, tabs, kit.SegmentedProps{})
			ui.Spacer(c)
			label := i18n.T(c, "search")
			ui.SearchField(c.Key("search"), &state.Search).Placeholder(label).Label(label).Width(240).MinWidth(0)
		})
		if state.Tab != previousTab {
			state.Selection.Reset()
		}
		query := strings.ToLower(strings.TrimSpace(state.Search))
		matches := func(title, path string) bool {
			return query == "" || strings.Contains(strings.ToLower(title), query) || strings.Contains(strings.ToLower(path), query)
		}
		var rows []func()
		icon, none := icons.Bot, "project_sessions_empty"
		archived := state.Tab == 1
		if archived {
			icon, none = icons.Archive, "backup_no_archived"
		}
		sessions := project.Conversations
		if state.Tab == 2 {
			sessions, icon, none = nil, icons.Terminal, "project_terminals_empty"
			for _, terminal := range state.Actions.Terminals() {
				title := terminal.Title
				if title == "" {
					title = i18n.T(c, "terminal")
				}
				if !matches(title, terminal.Path) {
					continue
				}
				rows = append(rows, func() {
					projectRecord(c, "terminal/"+terminal.ID, title, terminal.Path, icons.Terminal, false, false, nil).
						Disabled(state.Actions.OpenTerminal == nil).OnClick(func() { state.Actions.OpenTerminal(terminal.ID) })
				})
			}
		}
		var order []string
		visible := make(map[string]*viewmodel.Conversation)
		for _, session := range sessions {
			if session.Archived != archived || (!data.Sampled && session.Node != state.Node) || (state.Actions.VisibleSession != nil && !state.Actions.VisibleSession(session)) {
				continue
			}
			title := sidebar.Title(c, session)
			path := session.WorktreePath
			if path == "" {
				path = project.Path
			}
			if !matches(title, path) {
				continue
			}
			id := session.Node + "/" + session.ID
			order = append(order, id)
			visible[id] = session
			rows = append(rows, func() {
				selected := state.Selection.Has(id)
				row := projectRecord(c, id, title, path, nil, state.Pending && state.Opening == id, selected, project).
					Disabled(state.Pending || state.Actions.OpenSession == nil)
				row.ContextMenu(func(m *ui.Menu) {
					keys := state.Selection.Context(id, order)
					if !selected {
						c.Invalidate()
					}
					targets := make([]*viewmodel.Conversation, 0, len(keys))
					for _, key := range keys {
						targets = append(targets, visible[key])
					}
					data.BatchSessionMenu(c, m, targets)
				})
				row.OnClick(func() {
					if mods := c.Modifiers(); mods&(ui.Ctrl|ui.Cmd|ui.Shift) != 0 {
						state.Selection.Click(id, order, mods)
						return
					}
					state.Selection.Reset()
					state.Pending, state.Opening = true, id
					state.Actions.OpenSession(session, func(bool) { state.Pending, state.Opening = false, "" })
				})
			})
		}
		if query != "" {
			none = "connection_search_empty"
		}
		kit.List(c, len(rows), func(i int) { rows[i]() }, func() {
			kit.Result(c, kit.ResultProps{Icon: icon, Title: i18n.T(c, none)}).FillWidth()
		})
	})
}

// projectRecord is a row of the records' card that opens something, at the
// Settings row metrics: the icon in its slot (a spinner while busy), the
// title over the path, and the neutral hover fill across the card. A
// session's row leads with its project's glyph (user decision 2026-11-12)
// in place of icon.
func projectRecord(c *ui.Context, key, title, path string, icon *ui.SVG, busy, selected bool, project *viewmodel.Project) ui.Element {
	palette := theme.Of(c)
	row := ui.ButtonBase(c.Key(key)).Label(title).Padding(kit.RowPad, 16).Margin(0, -16).Gap(kit.RowIconGap).MinHeight(kit.RowMinHeight).
		Justify(ui.Start).Cursor(ui.CursorPointer).TextColor(palette.SurfaceForeground)
	switch {
	case selected:
		row.Background(palette.Selected()).AccessSelected(true)
	case row.Hovered():
		row.Background(palette.Hover)
	}
	return row.Children(func() {
		ui.Row(c.Key("lead")).Size(kit.RowIcon, kit.RowIcon).Shrink(0).Center().Children(func() {
			if busy {
				kit.Busy(c)
			} else if project != nil {
				kit.ProjectGlyph(c, project.Icon, project.Color, 18)
			} else {
				ui.Icon(c, icon).FontSize(18).TextColor(palette.MutedForeground)
			}
		})
		ui.Column(c.Key("details")).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
			ui.Text(c, title).FontSize(kit.RowFont).SingleLine()
			ui.Text(c, path).FontSize(kit.RowFont).SingleLine().TextColor(palette.Description())
		})
	})
}

func initializeGit(state *shell.ProjectOverview) {
	if state.Actions.Initialize == nil || state.Pending {
		return
	}
	state.Pending = true
	state.Actions.Initialize(func(ok bool) {
		state.Pending = false
		if ok {
			state.Initialize = false
		}
	})
}

func initializeDialog(c *ui.Context, state *shell.ProjectOverview) {
	if !state.Initialize || state.Pending {
		return
	}
	label := i18n.T(c, "git_initialize")
	open := state.Initialize
	switch kit.Confirm(c.Key("initialize-project").Key(state), &open, kit.Confirmation{
		Title: label, Message: i18n.T(c, "git_initialize_nested_confirm") + "\n\n" + strings.Join(state.Repositories, "\n"),
		Buttons: []string{i18n.T(c, "settings_cancel"), label}, Default: 1,
	}) {
	case 0:
		state.Initialize = false
	case 1:
		initializeGit(state)
	}
}
