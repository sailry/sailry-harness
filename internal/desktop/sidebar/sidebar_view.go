package sidebar

import (
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// hostButton opens the only monitor directly, or lists the available
// monitors and the settings shortcut in a menu above the footer.
func (s *State) hostButton(c *ui.Context, current viewmodel.Host, connected, known bool) {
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
	if known {
		status = i18n.T(c, "resource_offline")
		if connected {
			status, dot = i18n.T(c, "live_connected"), p.Success
		}
	}
	look := func(b ui.Element) {
		b.Key("sidebar-host")
		b.Style(st.Background(p.Surface))
		kit.GhostLook(c, b, selected).Label(title).Style(st.Width(st.Fill), st.Height(37), st.PaddingX(10), st.Gap(9), st.Radius(p.RadiusLg), st.TextColor(p.MutedForeground))
		if selected {
			b.AccessSelected(true).Style(st.Background(p.SidebarAccent), st.TextColor(p.SidebarAccentForeground))
		}
		b.Children(func() {
			ui.Icon(icons.Monitor).Style(st.FontSize(16), st.Shrink(0))
			ui.Text(title).Style(st.FontSize(kit.RowFont), st.Grow(1), st.Shrink(1), st.MinWidth(0), st.SingleLine(true), st.Ellipsis("…"))
			if status != "" {
				b.Description(status)
				ui.Box().Key("status").Style(st.Size(6), st.Shrink(0), st.Radius(3), st.Background(dot))
				ui.Text(status).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(0))
			}
		})
	}
	if len(hosts) == 1 && s.ManageHosts == nil {
		b := ui.ButtonBase()
		look(b)
		b.OnClick(func() { s.openHost(current.ID); s.changed() })
		return
	}
	kit.MenuButton(c, "sidebar-host", look, func(m *kit.Menu) {
		for _, h := range hosts {
			id := h.ID
			if m.Item(label(h)).Icon(icons.Platform(h.Platform)).Checked(id == current.ID).Chosen() {
				s.openHost(id)
				s.changed()
			}
		}
		if s.ManageHosts != nil {
			m.Separator()
			if m.Item(i18n.T(c, "settings_connections")).Icon(icons.Settings).Chosen() {
				s.ManageHosts()
				s.changed()
			}
		}
	}, kit.MenuOptions{At: st.AnchorTopStart, Self: st.AnchorBottomStart, Match: true, MaxHeight: 360})
}

// add is a group header's "+" button and optional leading header actions.
type add struct {
	label     string // i18n key, or the label itself when localized
	run       func()
	localized bool
	menu      func() []SessionMenuEntry
	extra     func(st.Color)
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
func section(c *ui.Context, s *State, group kit.SidebarGroup, plus *add, body func()) {
	key := group.Key
	group.Art, group.Open = groupIcons[key], s.opened(key)
	if key == "projects" && plus != nil {
		group.Actions = func(muted st.Color) { ui.Dynamic(func() { s.sortMenu(c, muted) }) }
		group.AddProject = plus.run
	} else if plus != nil {
		group.Actions = func(muted st.Color) {
			renderAdd := func() {
				if plus.run == nil && plus.menu == nil {
					return
				}
				label := plus.label
				if !plus.localized {
					label = i18n.T(c, label)
				}
				if plus.menu == nil {
					kit.IconButton(c, icons.Plus, label, 20, false).Key("add").Style(st.TextColor(muted)).OnClick(func() { plus.run(); s.changed() })
					return
				}
				kit.MenuButton(c, key+"/add", func(b ui.Element) {
					b.Key("add")
					kit.IconLook(c, b, icons.Plus, label, "", 20, false).Style(st.TextColor(muted))
				}, func(menu *kit.Menu) {
					menu.DynamicTail(func(items *kit.Menu) {
						for _, entry := range plus.menu() {
							if items.Item(entry.Label).Disabled(entry.Run == nil).Chosen() && entry.Run != nil {
								entry.Run()
								s.changed()
							}
						}
					})
				}, kit.MenuOptions{At: st.AnchorBottomEnd, Self: st.AnchorTopEnd})
			}
			if plus.extra != nil {
				ui.Row().Key("header-actions").Style(st.Gap(8), st.Align(st.Center)).Children(func() {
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
func (s *State) sortMenu(c *ui.Context, color st.Color) {
	label := i18n.T(c, "sidebar_sort")
	kit.MenuButton(c, "sidebar-sort", func(b ui.Element) {
		b.Key("sort")
		kit.IconLook(c, b, icons.ListFilter, label, "", 20, false).Style(st.TextColor(color))
	}, func(m *kit.Menu) {
		for _, o := range Sorts {
			if m.Item(i18n.T(c, o.Label)).Checked(o.Sort == s.sort()).Chosen() {
				*s.Sort = int(o.Sort)
				s.changed()
			}
		}
		m.Separator()
		if m.Item(i18n.T(c, "sidebar_sessions_active")).Checked(!s.Archived).Chosen() {
			s.Archived = false
			s.changed()
		}
		if m.Item(i18n.T(c, "sidebar_sessions_archived")).Checked(s.Archived).Chosen() {
			s.Archived = true
			s.changed()
		}
		m.Separator()
		if m.Item(i18n.T(c, "sidebar_toggle_two_line")).Checked(s.TwoLine).Chosen() {
			s.TwoLine = !s.TwoLine
			s.changed()
		}
	}, kit.MenuOptions{Fill: true})
}

func (s *State) moreButton(c *ui.Context, key string, indent float32) {
	label, arrow := i18n.T(c, "sidebar_sessions_more"), icons.ChevronDown
	if s.more[key] {
		label, arrow = i18n.T(c, "sidebar_sessions_less"), icons.ChevronUp
	}
	kit.Ghost(c, label, false).Key(key+"/more").Style(st.Width(st.Fill), st.Height(rowHeight), st.PaddingStart(indent), st.Gap(8), st.Justify(st.Start), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground })).Children(func() {
		ui.Icon(arrow).Style(st.FontSize(kit.IconFont), st.Shrink(0))
		ui.Text(label).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0), st.Ellipsis("…"))
	}).OnClick(func() { s.more[key] = !s.more[key]; s.changed() })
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
		Actions: func(color st.Color) { ui.Dynamic(func() { s.sortMenu(c, color) }) },
	}
	group.Draw(c, func() {
		ui.Column().Style(st.Gap(rowGap)).Children(func() {
			for _, pr := range s.projects() {
				if pr.Host == host {
					var extra func(*ui.Menu)
					if menu != nil {
						extra = func(m *ui.Menu) {
							if menu(pr.ID, m) {
								s.expand("project/" + pr.ID)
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
func (s *State) ProjectDirectoryWith(c *ui.Context, title, host string, actions func(st.Color), menu func(string, *ui.Menu) bool, children func(string), before func(), filter func(string) (bool, bool)) {
	group := kit.SidebarGroup{Key: "projects", Title: title, Art: groupIcons["projects"], Open: s.opened("projects"), Actions: actions}
	group.Draw(c, func() {
		ui.Column().Style(st.Gap(rowGap)).Children(func() {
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
							s.expand("project/" + pr.ID)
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
	s.open[key] = ui.NewSignal(true)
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
	s.directoryProjectRow(c, func() *viewmodel.Project { return pr }, selected, selectProject, extra, children)
}

func (s *State) directoryProjectRow(c *ui.Context, current func() *viewmodel.Project, selected bool, selectProject func(), extra func(*ui.Menu), children func()) {
	pr := ui.Untrack(current)
	status := ui.NewMemo(func() preview.Status { s.revision.Get(); return projectStatus(current()) })
	dot := func() { ui.Dynamic(func() { projectStatusDot(c, status.Get()) }) }
	row := kit.SidebarProjectRow{Key: pr.Host + "/" + pr.ID, Title: pr.Name, Icon: pr.Icon, Color: pr.Color, Open: s.opened("project/" + pr.ID), Selected: selected, Select: selectProject,
		Menu: func(m *ui.Menu) { s.projectMenuWith(c, m, current(), extra) },
		Trailing: func(hovered bool) {
			if pr.Offline {
				badge := ui.Text(i18n.T(c, "resource_offline")).Style(st.FontSize(kit.CaptionFont), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground }))
				label := i18n.T(c, "resource_offline_action")
				if !pr.LastSyncedAt.IsZero() {
					label = i18n.T(c, "resource_last_synced", "time", pr.LastSyncedAt.Format(time.RFC3339))
				}
				kit.Tooltip(c, badge, label)
			}
			if hovered {
				ui.Dynamic(func() {
					kit.IconButton(c, icons.Plus, i18n.T(c, "workspace_new_session"), 20, false).Key("new").Style(st.TextColor(func() st.Color { return theme.Of(c).MutedForeground })).OnClick(func() { s.newIn(current()); s.changed() })
				})
				dot()
			}
		},
	}
	// Contributions render in their own scope. Changes to an accessible
	// description update the project button, not every shell refresh.
	badge := ui.NewSignal("")
	// A window without badge contributions has no badge subtree to
	// replace. Still notice when a page starts or stops providing one.
	badgeRevision := ui.NewMemo(func() uint64 {
		revision := s.revision.Get()
		if s.ProjectRowBadge == nil {
			return 0
		}
		return revision + 1
	})
	row.Badge = func() string {
		ui.Dynamic(func() {
			revision := badgeRevision.Get()
			var label string
			if s.ProjectRowBadge != nil {
				label = s.ProjectRowBadge(c, current())
			}
			if label != badge.Peek() {
				// The contribution draws and returns its label in one call. Publish
				// only while this rendering still owns the current revision.
				ui.Watch(badgeRevision.Get, func(current, _ uint64) {
					if current == revision {
						badge.Set(label)
					}
				})
			}
		})
		dot()
		return ""
	}
	row.Description = func() string {
		desc := badge.Get()
		if statusDesc := projectStatusLabel(c, status.Get()); statusDesc != "" {
			if desc != "" {
				desc += ", "
			}
			desc += statusDesc
		}
		return desc
	}
	row.Draw(c, children)
}

func projectStatusLabel(c *ui.Context, status preview.Status) string {
	switch status {
	case preview.Unread, viewmodel.FailedUnread:
		return i18n.T(c, "notification_unread")
	case preview.Waiting:
		return i18n.T(c, "activity_waiting")
	case preview.Running:
		return i18n.T(c, "activity_running")
	}
	return ""
}

// Keep a project's status independent from its disclosure and session list.
func projectStatusDot(c *ui.Context, status preview.Status) {
	var tone func() st.Color
	switch status {
	case preview.Unread:
		tone = func() st.Color { return theme.Of(c).Success }
	case viewmodel.FailedUnread, preview.Running:
		tone = func() st.Color { return theme.Of(c).Primary }
	case preview.Waiting:
		tone = func() st.Color { return theme.Of(c).Warning }
	default:
		return
	}
	ui.Box().Style(st.Size(14), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center)).Children(func() {
		ui.Box().Key("project-status-dot").Style(st.Size(6), st.Radius(3), st.Background(tone))
	})
}

func sessionTitle(c *ui.Context, title string, selected func() bool) ui.Element {
	name := ui.Text(title).Key("title").Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.Grow(1), st.Shrink(1), st.MinWidth(0))
	name.Style(st.TextColor(func() st.Color {
		p := theme.Of(c)
		if selected() {
			return p.SidebarAccentForeground
		}
		return p.SecondaryInk()
	}))
	return kit.Level(c, name, kit.RowFont, title)
}

// sessionDetails describes the hover card of a session row: its title, then its project,
// branch and worktree path, right of the row and centered on it
// (Anchor::LeftCenter).
func sessionDetails(c *ui.Context, cv *preview.Conversation, pr *preview.Project) kit.Session {
	d := kit.Session{Title: Title(c, cv)}
	if pr != nil {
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
	return d
}

// SessionIndicator is the shared trailing slot for project and contact
// sessions. A live status takes the place of the timestamp.
func SessionIndicator(c *ui.Context, status viewmodel.Status, updated, now time.Time) {
	if status == viewmodel.Idle {
		if age := ageAt(c, updated, now); age != "" {
			sessionAge(c, func() string { return age })
		}
		return
	}
	ui.Box().Key("status").Style(st.Size(20), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center)).PassThrough(true).Children(func() {
		switch status {
		case viewmodel.Running:
			ui.DynamicOn(func() st.Color { return theme.Of(c).Primary }, func(color st.Color) {
				kit.BusyIn(c, color).Label(func() string { return i18n.T(c, "activity_running") })
			})
		case viewmodel.Waiting:
			kit.StatusDot(c, kit.Caution, i18n.T(c, "activity_waiting")).Style(st.Size(6))
		case viewmodel.Unread, viewmodel.FailedUnread:
			kit.StatusDot(c, unreadTone(status), i18n.T(c, "notification_unread")).Style(st.Size(6))
		}
	})
}

func sessionAge(c *ui.Context, age func() string) {
	ui.Text(age).Key("age").Style(st.FontSize(kit.BadgeFont), st.FontFeatures("tnum"), st.SingleLine(true), st.Shrink(0), st.TextColor(func() st.Color { return theme.Of(c).SecondaryInk() }))
}

// StatusMark is a tab's 12x12 status slot: the loader while it runs,
// the status dot in its tone while it waits or is unread, and a small dim
// dot at rest. One that does not run has no loader and asks for no frame.
func StatusMark(c *ui.Context, status preview.Status) ui.Element {
	slot := ui.Box().Style(st.Size(12), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center))
	switch status {
	case preview.Running:
		slot.Children(func() {
			ui.DynamicOn(func() st.Color { return theme.Of(c).Primary }, func(color st.Color) { kit.LoaderIn(c, 12, color) })
		})
	case preview.Waiting:
		slot.Children(func() { kit.StatusDot(c, kit.Caution, i18n.T(c, "activity_waiting")) })
	case preview.Unread, viewmodel.FailedUnread:
		slot.Children(func() { kit.StatusDot(c, unreadTone(status), i18n.T(c, "notification_unread")) })
	default:
		// At rest: a small dim dot, so every one has its mark.
		slot.Children(func() {
			ui.Box().Style(st.Size(6), st.Shrink(0), st.Radius(3), st.Dynamic(func() st.Attr { return st.Background(theme.Of(c).MutedForeground.Alpha(0.45)) }))
		})
	}
	return slot
}
