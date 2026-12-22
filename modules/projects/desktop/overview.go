package projectsdesktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// The window owns selection and search across overview mounts.
func renderOverview(c *ui.Context, state *shell.ProjectOverview, data shell.ProjectView) {
	if data.Current == nil {
		data.Current = func() *viewmodel.Project { return data.Project }
	}
	repository := ui.NewMemoFunc(func() shell.ProjectRepository {
		if state.Actions.Repository == nil {
			return shell.ProjectRepository{Known: data.Project.Branch != "", Branch: data.Project.Branch}
		}
		if data.Observe != nil {
			data.Observe()
		}
		r := state.Actions.Repository()
		r.Repositories = slices.Clone(r.Repositories)
		return r
	}, func(a, b shell.ProjectRepository) bool {
		return a.Known == b.Known && a.Directory == b.Directory && a.Branch == b.Branch && slices.Equal(a.Repositories, b.Repositories)
	})
	ui.Dynamic(func() { overviewBody(c, state, data, repository.Get()) })
}

func overviewBody(c *ui.Context, state *shell.ProjectOverview, data shell.ProjectView, repository shell.ProjectRepository) {
	revision := ui.NewSignal(0)
	refresh := func() { revision.Set(revision.Peek() + 1) }
	project := data.Project
	muted := func() style.Color { return theme.Of(c).MutedForeground }
	ui.ScrollView().Key("project-overview").Style(style.Grow(1), style.MinHeight(0), style.Padding(24)).Children(func() {
		ui.Column().Key("content").Style(style.Width(style.Fill), style.MaxWidth(theme.ContentWidth), style.Margin(16, style.AutoMargin), style.Gap(16)).Children(func() {
			ui.Row().Key("heading").Style(style.Gap(12)).Children(func() {
				ui.Text(project.Name).Style(style.FontSize(20), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				if project.Offline {
					badge := ui.Text(i18n.T(c, "resource_offline")).Style(style.FontSize(kit.RowFont), style.TextColor(muted))
					kit.Tooltip(c, badge, i18n.T(c, "resource_offline_action"))
				}
				if data.HostName != "" {
					ui.Text(data.HostName).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(muted))
				}
			})
			ui.Column().Key("location").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				// The path and the branch each lead with a 16 DIP icon, their
				// text level with each other's.
				ui.Row().Key("path").Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					ui.Icon(icons.Folder).Style(style.FontSize(16), style.Shrink(0), style.TextColor(muted))
					ui.Text(project.Path).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(muted))
				})
				if repository.Branch != "" && !(repository.Known && repository.Directory) {
					ui.Row().Key("repository").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Icon(icons.GitBranch).Style(style.FontSize(16), style.Shrink(0), style.TextColor(muted))
						ui.Text(repository.Branch).Style(style.FontSize(kit.RowFont), style.TextColor(muted))
					})
				}
			})
			ui.Row().Key("actions").Style(style.Gap(8), style.Wrap(true)).Children(func() {
				label := i18n.T(c, "workspace_new_session")
				kit.Primary(c, label, state.Actions.NewSession == nil).Key("new-session").Children(func() {
					ui.Icon(icons.Plus).Style(style.FontSize(16))
					ui.Text(label).Style(style.FontSize(kit.RowFont))
				}).OnClick(func() {
					if p := data.Current(); p != nil {
						state.Actions.NewSession(p)
					}
				})
				if state.Actions.NewTerminal != nil {
					projectResourceButton(c, data, "", sidebar.ProjectResourceAction{
						Label: "workspace_new_terminal", Icon: icons.Terminal,
						Open: func(project *viewmodel.Project, _ string) { state.Actions.NewTerminal(project) },
					})
				}
				for _, action := range state.Actions.ResourceActions {
					projectResourceButton(c, data, state.Actions.WorktreePath, action)
				}
				// A plain directory offers Git beside the project's other
				// actions; a repository shows its branch above them instead.
				if repository.Known && repository.Directory {
					ui.Dynamic(func() {
						revision.Get()
						label := i18n.T(c, "git_initialize")
						kit.SecondaryLook(c, ui.ButtonBase().Key("initialize").Label(label)).
							Disabled(project.Offline || state.Pending || state.Actions.Initialize == nil).Children(func() {
							if state.Pending && state.Opening == "" && !state.Initialize {
								kit.Busy(c)
							} else {
								ui.Icon(icons.GitBranch).Style(style.FontSize(16))
							}
							ui.Text(label).Style(style.FontSize(kit.RowFont))
						}).OnClick(func() {
							if len(repository.Repositories) > 0 {
								state.Repositories = append([]string(nil), repository.Repositories...)
								state.Initialize = true
								refresh()
							} else {
								initializeGit(state, refresh)
							}
						})
					})
				}
				if state.Actions.Controls != nil {
					state.Actions.Controls(c)
				}
			})
			projectRecordsView(c, data, state, revision, refresh)
		})
	})
	ui.Dynamic(func() { revision.Get(); initializeDialog(c, state, refresh) })
}

func projectResourceButton(c *ui.Context, data shell.ProjectView, path string, action sidebar.ProjectResourceAction) {
	label := i18n.T(c, action.Label)
	kit.SecondaryLook(c, ui.ButtonBase().Key(action.Label).Label(label)).Disabled(data.Project.Offline || action.Open == nil).Children(func() {
		if action.Icon != nil {
			ui.Icon(action.Icon).Style(style.FontSize(16))
		}
		ui.Text(label).Style(style.FontSize(kit.RowFont))
	}).OnClick(func() {
		if p := data.Current(); p != nil {
			action.Open(p, path)
		}
	})
}

// projectRecordsView is the project's active or archived sessions, searched
// in the list Settings pages use (kit.List: the filled
// card, rows apart by hairlines, the empty state inside it).
func projectRecordsView(c *ui.Context, data shell.ProjectView, state *shell.ProjectOverview, revision *ui.Signal[int], refresh func()) {
	project := data.Project
	ui.Column().Key("project-records").Style(style.Width(style.Fill), style.Gap(12), style.Padding(16, 0, 0, 0)).Children(func() {
		if state.Actions.Terminals == nil && state.Tab > 1 {
			state.Tab = 0
			state.Selection.Reset()
		}
		tab := ui.NewSignal(state.Tab)
		search := ui.NewSignal(state.Search)
		if data.Observe != nil {
			ui.Watch(func() string { data.Observe(); return state.Search }, func(query, _ string) { search.Set(query) })
		}
		ui.Watch(tab.Get, func(value, _ int) {
			if state.Tab == value {
				return
			}
			state.Tab = value
			state.Selection.Reset()
		})
		ui.Row().Key("toolbar").Style(style.Gap(16), style.Wrap(true)).Children(func() {
			tabs := []string{i18n.T(c, "workspace_sessions"), i18n.T(c, "project_archived")}
			if state.Actions.Terminals != nil {
				tabs = append(tabs, i18n.T(c, "project_terminals"))
			}
			kit.Segmented(c, "tabs", tab, tabs, kit.SegmentedProps{})
			ui.Spacer()
			label := i18n.T(c, "search")
			ui.SearchField(search).OnChange(func() { state.Search = search.Peek() }).Placeholder(label).Key("search").Label(label).Style(style.Width(240), style.MinWidth(0))
		})
		type record struct{ id, title, path string }
		// Keep event targets current even when a new snapshot has identical labels.
		var visible map[string]*viewmodel.Conversation
		records := ui.NewMemoFunc(func() []record {
			if data.Observe != nil {
				data.Observe()
			}
			current := tab.Get()
			query := strings.ToLower(strings.TrimSpace(search.Get()))
			matches := func(title, path string) bool {
				return query == "" || strings.Contains(strings.ToLower(title), query) || strings.Contains(strings.ToLower(path), query)
			}
			var rows []record
			if current == 2 {
				for _, terminal := range state.Actions.Terminals() {
					title := terminal.Title
					if title == "" {
						title = i18n.T(c, "terminal")
					}
					if matches(title, terminal.Path) {
						rows = append(rows, record{terminal.ID, title, terminal.Path})
					}
				}
				return rows
			}
			visible = make(map[string]*viewmodel.Conversation)
			p := data.Current()
			if p == nil {
				return nil
			}
			for _, session := range p.Conversations {
				if session.Archived != (current == 1) || (!data.Sampled && session.Node != state.Node) || (state.Actions.VisibleSession != nil && !state.Actions.VisibleSession(session)) {
					continue
				}
				title, path := sidebar.Title(c, session), session.WorktreePath
				if path == "" {
					path = p.Path
				}
				if !matches(title, path) {
					continue
				}
				id := session.Node + "/" + session.ID
				visible[id] = session
				rows = append(rows, record{id, title, path})
			}
			return rows
		}, slices.Equal[[]record])
		searching := ui.NewMemo(func() bool { return strings.TrimSpace(search.Get()) != "" })
		ui.Dynamic(func() {
			revision.Get()
			// A context menu is built inside a tracked read. Refresh its selection
			// after that read, only while this list is still mounted.
			var cancelRefresh func()
			ui.OnCleanup(func() {
				if cancelRefresh != nil {
					cancelRefresh()
				}
			})
			current := tab.Get()
			rows := records.Get()
			icon, none := icons.Bot, "project_sessions_empty"
			if current == 1 {
				icon, none = icons.Archive, "backup_no_archived"
			} else if current == 2 {
				icon, none = icons.Terminal, "project_terminals_empty"
			}
			if len(rows) == 0 && searching.Get() {
				none = "connection_search_empty"
			}
			order := make([]string, len(rows))
			for i, r := range rows {
				order[i] = r.id
			}
			kit.List(c, len(rows), func(i int) {
				r := rows[i]
				id := r.id
				if current == 2 {
					projectRecord(c, "terminal/"+id, r.title, r.path, icons.Terminal, false, false, nil).Disabled(state.Actions.OpenTerminal == nil).OnClick(func() { state.Actions.OpenTerminal(id) })
					return
				}
				selected := state.Selection.Has(id)
				row := projectRecord(c, id, r.title, r.path, nil, state.Pending && state.Opening == id, selected, project).
					Disabled(state.Pending || state.Actions.OpenSession == nil)
				row.ContextMenu(func(m *ui.Menu) {
					keys := state.Selection.Context(id, order)
					if !selected && cancelRefresh == nil {
						cancelRefresh = c.After(0, refresh)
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
						refresh()
						return
					}
					state.Selection.Reset()
					state.Pending, state.Opening = true, id
					refresh()
					state.Actions.OpenSession(visible[id], func(bool) { state.Pending, state.Opening = false, ""; refresh() })
				})
			}, func() {
				kit.Result(c, kit.ResultProps{Icon: icon, Title: i18n.T(c, none)}).Style(style.Width(style.Fill))
			})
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
	row := ui.ButtonBase().Key(key).Label(title).Style(style.Padding(kit.RowPad, 16), style.Margin(0, -16), style.Gap(kit.RowIconGap), style.MinHeight(kit.RowMinHeight), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.TextColor(palette.SurfaceForeground))
	switch {
	case selected:
		row.Style(style.Background(palette.Selected())).AccessSelected(true)
	default:
		row.Style(style.Hover(style.Background(palette.Hover)))
	}
	return row.Children(func() {
		ui.Row().Key("lead").Style(style.Size(kit.RowIcon, kit.RowIcon), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if busy {
				kit.Busy(c)
			} else if project != nil {
				kit.ProjectGlyph(c, project.Icon, project.Color, 18)
			} else {
				ui.Icon(icon).Style(style.FontSize(18), style.TextColor(palette.MutedForeground))
			}
		})
		ui.Column().Key("details").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
			ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			ui.Text(path).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(palette.Description()))
		})
	})
}

func initializeGit(state *shell.ProjectOverview, refresh func()) {
	if state.Actions.Initialize == nil || state.Pending {
		return
	}
	state.Pending = true
	refresh()
	state.Actions.Initialize(func(ok bool) {
		defer refresh()
		state.Pending = false
		if ok {
			state.Initialize = false
		}
	})
}

func initializeDialog(c *ui.Context, state *shell.ProjectOverview, refresh func()) {
	if !state.Initialize || state.Pending {
		return
	}
	label := i18n.T(c, "git_initialize")
	kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
		return kit.Confirmation{
			Title: label, Message: i18n.T(c, "git_initialize_nested_confirm") + "\n\n" + strings.Join(state.Repositories, "\n"),
			Buttons: []string{i18n.T(c, "settings_cancel"), label}, Default: 1,
		}
	}, func(choice int) {
		if choice == 1 {
			initializeGit(state, refresh)
		} else {
			state.Initialize = false
			refresh()
		}
	})
}
