//go:build !mygo1

package sidebar

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/picker"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func New(d *viewmodel.Data, selected string) *State {
	order := int(SortUpdated)
	return &State{Data: d, Selected: selected, Sort: &order, viewState: viewState{open: map[string]*bool{}}, more: map[string]bool{}, Picker: &picker.State{}}
}

// opened returns the expansion flag of a group or project, open at first.
func (s *State) opened(key string) *bool {
	if b, ok := s.open[key]; ok {
		return b
	}
	b := true
	s.open[key] = &b
	return &b
}

// Collapsed returns the projects whose conversations are hidden, which the
// shell keeps across launches.
func (s *State) Collapsed() []string {
	var out []string
	for _, p := range s.Data.Projects {
		if b, ok := s.open["project/"+p.ID]; ok && !*b {
			out = append(out, p.ID)
		}
	}
	return out
}

// SetCollapsed hides the conversations of the projects ids.
func (s *State) SetCollapsed(ids []string) {
	for _, id := range ids {
		closed := false
		s.open["project/"+id] = &closed
	}
}

// Reveal opens the projects group and a project's rows.
func (s *State) Reveal(id string) {
	*s.opened("projects") = true
	*s.opened("project/" + id) = true
}

// View builds the navigation column and its dialogs for standalone embedding.
func View(c *ui.Context, s *State) {
	Navigation(c, s)
	s.dialogs(c)
}

// Navigation builds only the navigation column. Window shells draw Dialogs in
// their overlay layer, including when this column is hidden or replaced.
func Navigation(c *ui.Context, s *State) {
	s.drawn = false
	if s.Actions != nil && s.Actions.Terminals != nil {
		s.terminalName = i18n.T(c, "terminal")
	}
	s.current = s.Current()
	s.syncRows(s.rowCurrent())
	var sections []Section
	if s.Sections != nil {
		sections = s.Sections(c)
	}

	kit.SidebarPane{
		Key: "sessions",
		Header: func() {
			s.workspaceHeader(c, sections)
		},
		Footer: func() {
			s.footer(c)
		},
	}.DrawGrouped(c, func() {
		pinned := s.pinned()
		if len(sections) > 0 || len(pinned) > 0 {
			// Leave most of the sidebar for projects even with long Bot threads.
			ui.Column(c.Key("session-groups")).MaxHeightPercent(45).Shrink(0).Gap(14).Children(func() {
				s.sections(c, sections, true)
				if len(pinned) > 0 {
					section(c, s, "pinned", i18n.T(c, "sidebar_pinned"), nil, func() {
						ui.Column(c).Gap(rowGap).Children(func() {
							limited(c, s, "pinned", pinnedIndent, pinned, func(cv *preview.Conversation) {
								s.conversation(c, cv, rowPinned)
							})
						})
					})
				}
				s.sections(c, sections, false)
			})
			ui.Box(c.Key("project-divider")).Height(1).Shrink(0).MarginX(12).Background(theme.Of(c).WorkspaceBorder()).PassThrough()
		}
		section(c, s, "projects", i18n.T(c, "projects"), &add{label: "project_add", run: func() { s.OpenEditor(nil) }}, func() {
			ui.Column(c).Gap(kit.SidebarRowGap).Children(func() {
				for _, pr := range s.projects() {
					s.project(c, pr)
				}
			})
		})
	})
}

// hostButton opens the only monitor directly, or lists the available
// monitors and the settings shortcut in a menu above the footer.
func (s *State) hostButton(c *ui.Context, current viewmodel.Host) {
	p := theme.Of(c)
	hosts := s.Data.Workspace.Hosts
	counts := viewmodel.HostNameCounts{}
	for _, h := range hosts {
		counts[s.hostTitle(c, h)]++
	}
	label := func(h viewmodel.Host) string { return counts.Label(s.hostTitle(c, h), h.ID) }
	title := label(current)
	selected := current.ID == s.SelectedHost
	var status string
	dot := p.MutedForeground
	if s.HostConnection != nil {
		if connected, known := s.HostConnection(current.ID); known {
			status = i18n.T(c, "resource_offline")
			if connected {
				status, dot = i18n.T(c, "live_connected"), p.Success
			}
		}
	}
	look := func(b ui.Element) {
		b.Background(p.Surface)
		kit.GhostLook(c, b, selected).Label(title).FillWidth().Height(37).PaddingX(10).Gap(9).Radius(p.RadiusLg).TextColor(p.MutedForeground)
		if selected {
			b.AccessSelected(true).Background(p.SidebarAccent).TextColor(p.SidebarAccentForeground)
		}
		b.Children(func() {
			ui.Icon(c, icons.Monitor).FontSize(16).Shrink(0)
			ui.Text(c, title).FontSize(kit.RowFont).Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
			if status != "" {
				b.Description(status)
				ui.Box(c.Key("status")).Size(6, 6).Shrink(0).Radius(3).Background(dot)
				ui.Text(c, status).FontSize(kit.RowFont).SingleLine().Shrink(0)
			}
		})
	}
	if len(hosts) == 1 && s.ManageHosts == nil {
		b := ui.ButtonBase(c.Key("sidebar-host"))
		look(b)
		b.OnClick(func() { s.openHost(current.ID) })
		return
	}
	kit.MenuButton(c.Key("sidebar-host"), "sidebar-host", look, func(m *kit.Menu) {
		for _, h := range hosts {
			id := h.ID
			if m.Item(label(h)).Icon(icons.Platform(h.Platform)).Checked(id == current.ID).Chosen() {
				s.openHost(id)
			}
		}
		if s.ManageHosts != nil {
			m.Separator()
			if m.Item(i18n.T(c, "settings_connections")).Icon(icons.Settings).Chosen() {
				s.ManageHosts()
			}
		}
	}, kit.MenuOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart, Match: true, MaxHeight: 360})
}

// add is a group header's "+" button and optional leading header actions.
type add struct {
	label     string // i18n key, or the label itself when localized
	run       func()
	localized bool
	menu      []SessionMenuEntry
	extra     func(ui.Color)
}

// groupIcons are the theme's icon.group.* slots of the groups; pinned
// conversations take the icon.group.recent slot.
var groupIcons = map[string]string{"pinned": "group.recent", "unassigned": "group.unassigned", "projects": "group.projects"}

// section is a collapsible group under a muted title whose chevron shows
// while the pointer is over it. Its actions always show at the header's
// right, as the rows' buttons: the projects' sort menu, then the group's
// "+" when it has one. A theme with an icon for the group shows it before
// the title. The group grows open and closed (MyGo's collapsible motion);
// an empty one is its header alone.
func section(c *ui.Context, s *State, key, title string, plus *add, body func()) {
	group := kit.SidebarGroup{Key: key, Title: title, Art: groupIcons[key], Open: s.opened(key)}
	if key == "projects" && plus != nil {
		group.Actions = func(muted ui.Color) { s.sortMenu(c, muted) }
		group.AddProject = plus.run
	} else if plus != nil {
		group.Actions = func(muted ui.Color) {
			renderAdd := func() {
				if plus.run == nil && len(plus.menu) == 0 {
					return
				}
				label := plus.label
				if !plus.localized {
					label = i18n.T(c, label)
				}
				if len(plus.menu) == 0 {
					kit.IconButton(c.Key("add"), icons.Plus, label, 20, false).TextColor(muted).OnClick(plus.run)
					return
				}
				kit.MenuButton(c.Key("add"), key+"/add", func(b ui.Element) {
					kit.IconLook(c, b, icons.Plus, label, "", 20, false).TextColor(muted)
				}, func(menu *kit.Menu) {
					for _, entry := range plus.menu {
						if menu.Item(entry.Label).Disabled(entry.Run == nil).Chosen() {
							entry.Run()
						}
					}
				}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
			}
			if plus.extra != nil {
				ui.Row(c.Key("header-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
					plus.extra(muted)
					renderAdd()
				})
				return
			}
			renderAdd()
		}
	}
	group.DrawScrollable(c, key == "projects", body)
}

// sortMenu is the projects' sort button: a menu of the orders with a fill
// on the one chosen, which also orders the conversations of the chats and
// of each project.
func (s *State) sortMenu(c *ui.Context, color ui.Color) {
	label := i18n.T(c, "sidebar_sort")
	kit.MenuButton(c.Key("sort"), "sidebar-sort", func(b ui.Element) {
		kit.IconLook(c, b, icons.ListFilter, label, "", 20, false).TextColor(color)
	}, func(m *kit.Menu) {
		for _, o := range Sorts {
			if m.Item(i18n.T(c, o.Label)).Checked(o.Sort == s.sort()).Chosen() {
				*s.Sort = int(o.Sort)
			}
		}
		m.Separator()
		if m.Item(i18n.T(c, "sidebar_sessions_active")).Checked(!s.Archived).Chosen() {
			s.Archived = false
		}
		if m.Item(i18n.T(c, "sidebar_sessions_archived")).Checked(s.Archived).Chosen() {
			s.Archived = true
		}
		m.Separator()
		if m.Item(i18n.T(c, "sidebar_toggle_two_line")).Checked(s.TwoLine).Chosen() {
			s.TwoLine = !s.TwoLine
		}
	}, kit.MenuOptions{Fill: true})
}

// limited applies one expansion toggle to the entire group.
func limited[T any](c *ui.Context, s *State, key string, indent float32, list []T, row func(T)) {
	n, more := Window(len(list), s.more[key])
	for i := range n {
		row(list[i])
	}
	if more {
		s.moreButton(c, key, indent)
	}
}

func (s *State) moreButton(c *ui.Context, key string, indent float32) {
	label, arrow := i18n.T(c, "sidebar_sessions_more"), icons.ChevronDown
	if s.more[key] {
		label, arrow = i18n.T(c, "sidebar_sessions_less"), icons.ChevronUp
	}
	kit.Ghost(c.Key(key+"/more"), label, false).FillWidth().Height(rowHeight).PaddingStart(indent).Gap(8).Justify(ui.Start).
		TextColor(theme.Of(c).MutedForeground).Children(func() {
		ui.Icon(c, arrow).FontSize(kit.IconFont).Shrink(0)
		ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
	}).OnClick(func() { s.more[key] = !s.more[key] })
}

// ProjectDirectory draws local inventory folders, sharing the conversation
// sidebar's sorting, group disclosure, native menus and per-project preferences.
func (s *State) ProjectDirectory(c *ui.Context, title, host string, create func(), children func(string, bool)) {
	s.ProjectDirectoryMenu(c, title, host, create, nil, children)
}

// ProjectDirectoryMenu is ProjectDirectory whose project rows let menu add
// product items after the Shell's new-session item. A menu that reports a
// chosen item opens the project's disclosure so its result shows. A nil
// menu is ProjectDirectory.
func (s *State) ProjectDirectoryMenu(c *ui.Context, title, host string, create func(), menu func(string, *ui.Menu) bool, children func(string, bool)) {
	group := kit.SidebarGroup{Key: "projects", Title: title, Art: groupIcons["projects"], Open: s.opened("projects"), AddProject: create,
		Actions: func(color ui.Color) { s.sortMenu(c, color) },
	}
	group.Draw(c, func() {
		ui.Column(c).Gap(rowGap).Children(func() {
			for _, pr := range s.projects() {
				if pr.Host == host {
					var extra func(*ui.Menu)
					if menu != nil {
						extra = func(m *ui.Menu) {
							if menu(pr.ID, m) {
								*s.opened("project/" + pr.ID) = true
							}
						}
					}
					s.directoryProject(c, pr, false, nil, extra, func() { children(pr.ID, s.Archived) })
				}
			}
		})
	})
}

// ProjectDirectoryWith is ProjectDirectoryMenu with the page's own header
// actions, and children for live entries only. before draws above the
// projects; filter, when set, lists a project only where shown and holds it
// open where open, leaving its saved disclosure as it was.
func (s *State) ProjectDirectoryWith(c *ui.Context, title, host string, actions func(ui.Color), menu func(string, *ui.Menu) bool, children func(string), before func(), filter func(string) (bool, bool)) {
	group := kit.SidebarGroup{Key: "projects", Title: title, Art: groupIcons["projects"], Open: s.opened("projects"), Actions: actions}
	group.Draw(c, func() {
		ui.Column(c).Gap(rowGap).Children(func() {
			if before != nil {
				before()
			}
			for _, pr := range s.projects() {
				if pr.Host != host {
					continue
				}
				forced := false
				if filter != nil {
					shown, open := filter(pr.ID)
					if !shown {
						continue
					}
					forced = open
				}
				var extra func(*ui.Menu)
				if menu != nil {
					extra = func(m *ui.Menu) {
						if menu(pr.ID, m) {
							*s.opened("project/" + pr.ID) = true
						}
					}
				}
				if forced {
					s.directoryProjectOpen(c, pr, extra, func() { children(pr.ID) })
					continue
				}
				s.directoryProject(c, pr, false, nil, extra, func() { children(pr.ID) })
			}
		})
	})
}

// directoryProjectOpen is directoryProject held open: its chevron folds it
// only for as long as it is held.
func (s *State) directoryProjectOpen(c *ui.Context, pr *viewmodel.Project, extra func(*ui.Menu), children func()) {
	key := "project/" + pr.ID
	saved := s.open[key]
	open := true
	s.open[key] = &open
	s.directoryProject(c, pr, false, nil, extra, children)
	if saved != nil {
		s.open[key] = saved
	} else {
		delete(s.open, key)
	}
}

// DirectoryProject binds the common row to this window's persisted project
// disclosure, native context menu, offline state and new-session action.
func (s *State) DirectoryProject(c *ui.Context, pr *viewmodel.Project, selected bool, selectProject, children func()) {
	s.directoryProject(c, pr, selected, selectProject, nil, children)
}

func (s *State) directoryProject(c *ui.Context, pr *viewmodel.Project, selected bool, selectProject func(), extra func(*ui.Menu), children func()) {
	p := theme.Of(c)
	row := kit.SidebarProjectRow{Key: pr.Host + "/" + pr.ID, Title: pr.Name, Icon: pr.Icon, Color: pr.Color, Open: s.opened("project/" + pr.ID), Selected: selected, Select: selectProject,
		Menu: func(m *ui.Menu) { s.projectMenuWith(c, m, pr, extra) },
		Trailing: func(hovered bool) {
			if pr.Offline {
				badge := ui.Text(c, i18n.T(c, "resource_offline")).FontSize(kit.CaptionFont).TextColor(p.MutedForeground)
				label := i18n.T(c, "resource_offline_action")
				if !pr.LastSyncedAt.IsZero() {
					label = i18n.T(c, "resource_last_synced", "time", pr.LastSyncedAt.Format(time.RFC3339))
				}
				kit.Tooltip(c, badge, label)
			}
			if hovered {
				kit.IconButton(c.Key("new"), icons.Plus, i18n.T(c, "workspace_new_session"), 20, false).TextColor(p.MutedForeground).OnClick(func() { s.newIn(pr) })
				projectStatusDot(c, pr)
			}
		},
	}
	row.Badge = func() string {
		var desc string
		if s.ProjectRowBadge != nil {
			desc = s.ProjectRowBadge(c, pr)
		}
		if statusDesc := projectStatusDot(c, pr); statusDesc != "" {
			if desc != "" {
				desc += ", "
			}
			desc += statusDesc
		}
		return desc
	}
	row.Draw(c, children)
}

// projectStatusDot draws the project's aggregate active status dot centered
// inside a 14x14 slot next to the disclosure chevron.
func projectStatusDot(c *ui.Context, pr *preview.Project) string {
	p := theme.Of(c)
	var tone ui.Color
	var label string
	switch projectStatus(pr) {
	case preview.Unread:
		tone = p.Success
		label = i18n.T(c, "notification_unread")
	case viewmodel.FailedUnread:
		tone = p.Primary
		label = i18n.T(c, "notification_unread")
	case preview.Waiting:
		tone = p.Warning
		label = i18n.T(c, "activity_waiting")
	case preview.Running:
		tone = p.Primary
		label = i18n.T(c, "activity_running")
	default:
		return ""
	}
	ui.Box(c.Key("project-status-slot")).Size(14, 14).Shrink(0).Center().Children(func() {
		ui.Box(c.Key("project-status-dot")).Size(6, 6).Radius(3).Background(tone)
	})
	return label
}

func sessionTitle(c *ui.Context, title string, selected bool) ui.Element {
	name := ui.Text(c.Key("title"), title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
	if !selected {
		name.TextColor(theme.Of(c).SecondaryInk())
	}
	return kit.Level(c, name, kit.RowFont, title)
}

// conversation shows a title and either status or age, and on hover a
// pin and an archive button. Double-clicking the title edits it in place.
// Its right-click menu is the system's and its details show in a hover card.
// It drags onto the workspace to open in a split, wearing the drag preview's look.
func (s *State) conversation(c *ui.Context, cv *preview.Conversation, kind rowKind) {
	p := theme.Of(c)
	editing := s.renamingRow(cv) && !s.drawn && (s.renameKind == rowAny || s.renameKind == kind)
	position := sessionPosition{selectionKey(cv), kind}
	title := Title(c, cv)
	row := c.Key(RowKey(cv))
	var b ui.Element
	if editing {
		s.drawn = true
		b = ui.Row(row).Center().Shrink(0)
	} else {
		b = ui.ButtonBase(row).Label(title).ContextMenu(func(m *ui.Menu) {
			wasSelected := s.rows.Has(position.key)
			s.sessionMenu(c, m, cv)
			if !wasSelected && s.rows.Has(position.key) {
				s.rows.anchor = position
				c.Invalidate()
			}
		})
	}
	hovered := b.Hovered()
	indent := float32(pinnedIndent)
	if kind == rowTree {
		indent = treeIndent
	}
	selected := s.rows.Has(position.key) && !s.SectionShown
	text := kit.SidebarRowLook(c, b, selected, cv.Status == preview.Running, editing, indent)
	b.Height(rowHeight)
	twoLine := s.TwoLine && !editing
	if twoLine {
		b.Height(kit.SidebarDetailRowHeight).AlignItems(ui.Center)
	}
	if !editing {
		b.Drag(panes.Drag{Target: panes.Target{Kind: panes.Session, ID: cv.ID}, Node: cv.Node})
		switch {
		case kind == rowPinned:
			s.reorder(c, b, cv, func(source *preview.Conversation) bool { return source.Pinned },
				func(source *preview.Conversation, after bool) { s.MovePin(source, cv, after) })
		case kind == rowTree && s.sort() == SortCreated:
			// The manual order is the Node's, which only the creation order
			// shows.
			s.reorder(c, b, cv, func(source *preview.Conversation) bool { return s.sessionDrag(source, cv) },
				func(source *preview.Conversation, after bool) { s.MoveSession(source, cv, after) })
		}
		s.details(c, b, cv)
		if kit.DragChip(c, b, title) {
			return
		}
		b.OnClick(func() { s.clickRow(cv, position, b.ClickModifiers()) })
	}
	// Both row densities use the same title, hover actions and trailing slot.
	titleLine := func() {
		if editing {
			s.renameTitle(c, cv, text)
			return
		}
		name := sessionTitle(c, title, selected)
		if !cv.Archived && b.DoubleClicked() && !selectingRows(c.Modifiers()|b.ClickModifiers()) && name.Hovered() {
			s.startRename(cv, kind)
		}
		if !cv.Offline && s.nonMainWorktree(cv) {
			ui.Icon(c, icons.Network).FontSize(14).TextColor(p.MutedForeground).Label(cv.Worktree)
		}
		if hovered {
			if cv.Archived {
				kit.IconButton(c.Key("unarchive"), icons.Inbox, i18n.T(c, "backup_unarchive"), 20, false).TextColor(p.MutedForeground).
					OnClick(func() { s.unarchive(cv) })
				return
			}
			icon, label := icons.Pin, i18n.T(c, "workspace_pin")
			if cv.Pinned {
				icon, label = icons.PinOff, i18n.T(c, "workspace_unpin")
			}
			kit.IconButton(c.Key("pin"), icon, label, 20, false).TextColor(p.MutedForeground).
				OnClick(func() { s.TogglePin(cv) })
			kit.IconButton(c.Key("archive"), icons.Inbox, i18n.T(c, "workspace_archive"), 20, false).TextColor(p.MutedForeground).Disabled(!s.canArchive(cv)).
				OnClick(func() { s.archive(c, cv) })
			if cv.Status.IsUnread() && !cv.Offline {
				SessionIndicator(c, cv.Status, cv.Updated, c.Now())
			}
			return
		}
		if kind == rowPinned && !twoLine {
			if pr := s.Data.ProjectHolding(cv); pr != nil {
				ui.Text(c, pr.Name).FontSize(kit.RowFont).SingleLine().MaxWidth(80).TextColor(p.MutedForeground)
			}
		}
		if cv.Offline {
			ui.Icon(c, icons.Network).FontSize(14).Shrink(0).Label(i18n.T(c, "resource_offline")).TextColor(p.MutedForeground)
			return
		}
		now := preview.Now
		if s.Actions != nil {
			now = c.Now()
		}
		SessionIndicator(c, cv.Status, cv.Updated, now)
	}
	if !twoLine {
		b.TextColor(text).Children(titleLine)
		return
	}
	b.TextColor(text).Children(func() {
		ui.Column(c.Key("two-line")).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c.Key("top")).FillWidth().Gap(6).AlignItems(ui.Center).Children(titleLine)
			if subIcon, subText := s.conversationSubtitle(c, cv, kind); subText != "" {
				ui.Row(c.Key("sub")).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					if subIcon != nil {
						ui.Icon(c, subIcon).FontSize(11).TextColor(p.MutedForeground.Alpha(0.7)).Shrink(0)
					}
					ui.Text(c.Key("sub-text"), subText).FontSize(kit.RowFont).SingleLine().Ellipsis("…").TextColor(p.SecondaryInk())
				})
			}
		})
	})
}

// reorder makes a row, which drags its session, take another row that it
// accepts to a new place before or after it, a 2 DIP line showing where it
// would go: a pinned row among the pinned, a project's row among the
// project's.
func (s *State) reorder(c *ui.Context, b ui.Element, cv *preview.Conversation, accepts func(*preview.Conversation) bool, move func(source *preview.Conversation, after bool)) {
	if b.Dragging() {
		b.Opacity(0.5)
	}
	other := func(d panes.Drag) *preview.Conversation {
		if source := s.dragged(d); source != nil && source != cv && accepts(source) {
			return source
		}
		return nil
	}
	if v, over := ui.DragOver[panes.Drag](b); over && other(v) != nil {
		_, y, _ := b.PointerPosition()
		after := y >= b.Bounds().H/2
		line := ui.Box(c.Key("drop")).Absolute().Left(0).Right(0).Height(2).Radius(1).Background(theme.Of(c).Primary).PassThrough()
		if after {
			line.Bottom(-1)
		} else {
			line.Top(-1)
		}
	}
	if v, ok := ui.Drop[panes.Drag](b); ok {
		if source := other(v); source != nil {
			_, y, _ := b.PointerPosition()
			move(source, y >= b.Bounds().H/2)
		}
	}
}

// details shows the hover card of a session row: its title, then its project,
// branch and worktree path, right of the row and centered on it
// (Anchor::LeftCenter).
func (s *State) details(c *ui.Context, row ui.Element, cv *preview.Conversation) {
	d := kit.Session{Title: Title(c, cv)}
	if pr := s.Data.ProjectHolding(cv); pr != nil {
		d.Project, d.Branch, d.Path = pr.Name, pr.Branch, pr.Path
		for _, w := range pr.Worktrees {
			if cv.Worktree != "" && w.Branch == cv.Worktree {
				d.Branch, d.Path = w.Branch, w.Path
			}
		}
		if cv.WorktreePath != "" {
			d.Path = cv.WorktreePath
		}
	}
	kit.SessionCard(c, row, d, true, kit.Right, func(card ui.Element) {
		card.AttachTo(row, ui.AnchorRight, ui.AnchorLeft).MarginStart(8)
	})
}

// SessionIndicator is the shared trailing slot for project and contact
// sessions. A live status takes the place of the timestamp.
func SessionIndicator(c *ui.Context, status viewmodel.Status, updated, now time.Time) {
	p := theme.Of(c)
	if status == viewmodel.Idle {
		if age := ageAt(c, updated, now); age != "" {
			ui.Text(c.Key("age"), age).FontSize(kit.BadgeFont).FontFeatures("tnum").SingleLine().Shrink(0).TextColor(p.SecondaryInk())
		}
		return
	}
	ui.Box(c.Key("status")).Size(20, 20).Shrink(0).Center().PassThrough().Children(func() {
		switch status {
		case viewmodel.Running:
			kit.BusyIn(c, p.Primary).Label(i18n.T(c, "activity_running"))
		case viewmodel.Waiting:
			kit.StatusDot(c, kit.Caution, i18n.T(c, "activity_waiting")).Size(6, 6)
		case viewmodel.Unread, viewmodel.FailedUnread:
			kit.StatusDot(c, unreadTone(status), i18n.T(c, "notification_unread")).Size(6, 6)
		}
	})
}

// StatusMark is a tab's 12x12 status slot: the loader while it runs,
// the status dot in its tone while it waits or is unread, and a small dim
// dot at rest. One that does not run has no loader and asks for no frame.
func StatusMark(c *ui.Context, st preview.Status) ui.Element {
	slot := ui.Box(c).Size(12, 12).Shrink(0).Center()
	switch st {
	case preview.Running:
		slot.Children(func() { kit.LoaderIn(c, 12, theme.Of(c).Primary) })
	case preview.Waiting:
		slot.Children(func() { kit.StatusDot(c, kit.Caution, i18n.T(c, "activity_waiting")) })
	case preview.Unread, viewmodel.FailedUnread:
		slot.Children(func() { kit.StatusDot(c, unreadTone(st), i18n.T(c, "notification_unread")) })
	default:
		// At rest: a small dim dot, so every one has its mark.
		slot.Children(func() { ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(theme.Of(c).MutedForeground.Alpha(0.45)) })
	}
	return slot
}

type viewState struct {
	open                  map[string]*bool
	drawn, secRenameFocus bool
}

func (s *State) expanded(key string) bool { return *s.opened(key) }
func (s *State) expand(key string)        { *s.opened(key) = true }

// project is a project row and, while it is open, its conversations hanging
// from the tree guide. They grow in and out as it opens and closes. Its
// right-click menu is the system's.
func (s *State) project(c *ui.Context, pr *preview.Project) {
	rows := s.projectRows(pr)
	var children func()
	if len(rows) > 0 {
		children = func() {
			kit.SidebarTree(c, func() {
				limited(c, s, pr.Host+"/"+pr.ID, treeIndent, rows, func(row projectRow) {
					if row.conversation != nil {
						s.conversation(c, row.conversation, rowTree)
					} else {
						s.terminal(c, *row.terminal, row.title)
					}
				})
			})
		}
	}
	s.DirectoryProject(c, pr, false, nil, children)
}
