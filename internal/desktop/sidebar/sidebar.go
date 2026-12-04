// Package sidebar is the conversation navigation beside the rail: pinned
// conversations, chats without a project, and projects with their
// conversations as a tree.
package sidebar

import (
	"fmt"
	"slices"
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

// Layout metrics.
const (
	rowHeight = 28
	indent    = 30 // conversation rows under a project
	guideX    = 16 // the status slot's center, from the row's left edge
	rowGap    = 2  // between rows, so two highlighted rows stay apart
)

// State is the sidebar's part of the app state.
type State struct {
	Data         *viewmodel.Data
	Actions      *Actions
	Sample       Sample
	Metrics      *Metrics
	Selected     string // conversation ID
	SelectedHost string
	// SectionShown is set while a Section row's page shows: no session row
	// is drawn as the current one.
	SectionShown bool
	// FooterHost is the host of the selected conversation, which the footer
	// names and whose metrics it shows; the runtime sets it. Empty falls back
	// to the local host.
	FooterHost string
	// ManageHosts opens Settings → Remote connections from the footer's host
	// menu; nil leaves the entry out.
	ManageHosts func()
	// Sections and NewSessionEntries are what native pages add: groups after
	// Pinned, and items in New session's menu. The shell sets them.
	SessionMenuActions func(*ui.Context, *ui.Menu, SessionMenuTarget)
	ProjectRowBadge    func(*ui.Context, *viewmodel.Project) string
	ProjectMenuActions func(*ui.Context, *ui.Menu, *viewmodel.Project)
	Sections           func(*ui.Context) []Section
	NewSessionEntries  func(*ui.Context) []NewSessionEntry
	// Terminal is the project terminal the workspace shows, whose row is
	// selected instead of a conversation's; the shell sets it.
	Terminal     string
	terminalName string // localized fallback used by display and range selection
	Preview             bool
	Archived            bool // show archived sessions across the sidebar, without changing selection
	HideStandaloneChats bool // hide projectless standalone chats and replace New session with Add project
	// Sort is the order of the projects and of the conversations in the
	// chats and in each project, as a Sort: the session order preference,
	// which the sort menu sets. New gives the sidebar its own, SortUpdated;
	// the shell points it at the setting.
	Sort *int
	// selection is the host a row or pane chose Selected on (SelectOn); it
	// holds while Selected still names that ID.
	selection rowKey
	// current is the selected conversation as this build's rows show it.
	current *viewmodel.Conversation
	rows    sidebarSelection
	// shown is set when the sidebar opens a conversation, also the selected
	// one; the shell takes it to go back to the conversation.
	shown bool
	// asked is set when New session is asked; the shell takes it to put the
	// focus in the draft's editor.
	asked   bool
	open    map[string]*bool
	more    map[string]bool
	created int

	renaming         string // the conversation renamed in place
	draft            string // its title as typed
	drawn            bool   // its input has been built this frame
	renameKind       rowKind
	renameTarget     *viewmodel.Conversation
	renamePending    bool
	renameGeneration uint64

	editor           Editor
	editorGeneration uint64
	// Picker is the window's file and directory picker, which the project
	// editor and Open folder use; the shell builds it over the dialogs.
	Picker   *picker.State
	catalogs map[string]*picker.Catalog // the preview's sample directories, by host
	confirm  confirm
}

// confirm is the one confirmation the sidebar shows at a time: archive in
// the preview, deleting a session, or removing a project.
type confirm struct {
	open                   bool
	title, message, action string
	run                    func()
}

func New(d *viewmodel.Data, selected string) *State {
	order := int(SortUpdated)
	return &State{Data: d, Selected: selected, Sort: &order, open: map[string]*bool{}, more: map[string]bool{}, Picker: &picker.State{}}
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

// pinned returns the pinned group's conversations in their order.
func (s *State) pinned() []*preview.Conversation {
	if s.Archived {
		return nil
	}
	var pinned []*preview.Conversation
	s.each(func(cv *preview.Conversation) {
		if cv.Pinned && !cv.Archived {
			pinned = append(pinned, cv)
		}
	})
	return OrderPinsFunc(pinned, func(cv *preview.Conversation) Pin {
		return Pin{ID: cv.ID, Order: cv.PinOrder, LastRun: cv.Updated, Created: cv.Created}
	})
}

// each runs fn on every conversation: those without a project, then each
// project's.
func (s *State) each(fn func(cv *preview.Conversation)) {
	if !s.HideStandaloneChats {
		for _, cv := range s.Data.Unassigned {
			fn(cv)
		}
	}
	for _, p := range s.Data.Projects {
		for _, cv := range p.Conversations {
			fn(cv)
		}
	}
}

// sort is the order chosen, SortUpdated for a value that is none.
func (s *State) sort() Sort {
	if *s.Sort < int(SortCreated) || *s.Sort > int(SortName) {
		return SortUpdated
	}
	return Sort(*s.Sort)
}

// sessions returns the conversations in the chosen archive mode and order.
// The list is in creation order, newest first.
func (s *State) sessions(list []*preview.Conversation) []*preview.Conversation {
	var shown []*preview.Conversation
	for _, cv := range list {
		if cv.Archived == s.Archived {
			shown = append(shown, cv)
		}
	}
	return SortedFunc(shown, s.sort(), func(cv *preview.Conversation) Entry {
		return Entry{ID: cv.ID, Name: cv.Title, Updated: cv.Updated}
	})
}

// projects returns the projects in the order chosen. The data lists them
// oldest first; a project's last run is the latest of its conversations'.
func (s *State) projects() []*preview.Project {
	entries := map[*preview.Project]Entry{}
	var list []*preview.Project
	for _, pr := range slices.Backward(s.Data.Projects) {
		e := Entry{ID: pr.ID, Name: pr.Name}
		for _, cv := range pr.Conversations {
			if cv.Archived == s.Archived && cv.Updated.After(e.Updated) {
				e.Updated = cv.Updated
			}
		}
		entries[pr] = e
		list = append(list, pr)
	}
	return SortedFunc(list, s.sort(), func(pr *preview.Project) Entry { return entries[pr] })
}

// Order is the order of next and previous conversation: pinned, chats, then
// each project's, as the sidebar lists them, without repeats.
func (s *State) Order() []string {
	seen := map[string]bool{}
	var ids []string
	add := func(list []*preview.Conversation) {
		for _, cv := range list {
			if !seen[cv.ID] {
				seen[cv.ID] = true
				ids = append(ids, cv.ID)
			}
		}
	}
	add(s.pinned())
	for _, p := range s.projects() {
		add(s.sessions(p.Conversations))
	}
	if !s.HideStandaloneChats {
		add(s.sessions(s.Data.Unassigned))
	}
	return ids
}

// View builds the navigation column's content.
func View(c *ui.Context, s *State) {
	s.drawn = false
	if s.Actions != nil && s.Actions.Terminals != nil {
		s.terminalName = i18n.T(c, "terminal")
	}
	s.current = s.Current()
	s.syncRows(s.rowCurrent())
	kit.SidebarPane{
		Key: "sessions",
		Header: func() {
			if s.HideStandaloneChats {
				kit.NewSessionButton(c, "add-project", i18n.T(c, "project_add")).OnClick(func() { s.OpenEditor(nil) })
				return
			}
			s.newSessionButton(c, i18n.T(c, "conversation"))
		},
		Footer: func() {
			s.footer(c)
		},
	}.Draw(c, func() {
		var sections []Section
		if s.Sections != nil {
			sections = s.Sections(c)
		}
		s.sections(c, sections, true)
		// Hosts are not a group: the rail's host button names the current one and opens
		// its monitor (Settings → Remote connections lists every device).
		if pinned := s.pinned(); len(pinned) > 0 {
			section(c, s, "pinned", i18n.T(c, "sidebar_pinned"), nil, func() {
				ui.Column(c).Gap(rowGap).Children(func() {
					limited(c, s, "pinned", pinned, func(cv *preview.Conversation) {
						s.conversation(c, cv, rowPinned)
					})
				})
			})
		}
		s.sections(c, sections, false)
		section(c, s, "projects", i18n.T(c, "projects"), &add{label: "project_add", run: func() { s.OpenEditor(nil) }}, func() {
			ui.Column(c).Gap(rowGap).Children(func() {
				for _, pr := range s.projects() {
					s.project(c, pr)
				}
			})
		})
		if !s.HideStandaloneChats {
			section(c, s, "unassigned", i18n.T(c, "sessions_unassigned"), &add{label: "workspace_new_session", run: s.NewChat}, func() {
				ui.Column(c).Gap(rowGap).Children(func() {
					limited(c, s, "unassigned", s.sessions(s.Data.Unassigned), func(cv *preview.Conversation) {
						s.conversation(c, cv, rowPlain)
					})
				})
			})
		}
	})
	s.dialogs(c)
}

// footerHost is the host the rail's host button names: the runtime's,
// else the local one, else the first.
func (s *State) footerHost() (viewmodel.Host, bool) {
	if s.Data == nil || s.Data.Workspace == nil || len(s.Data.Workspace.Hosts) == 0 {
		return viewmodel.Host{}, false
	}
	hosts := s.Data.Workspace.Hosts
	for _, want := range []string{s.SelectedHost, s.FooterHost} {
		for _, h := range hosts {
			if want != "" && h.ID == want {
				return h, true
			}
		}
	}
	for _, h := range hosts {
		if h.Local {
			return h, true
		}
	}
	return hosts[0], true
}

func (s *State) hostTitle(c *ui.Context, host viewmodel.Host) string {
	title := host.Name
	if title == "" {
		title = host.ID
	}
	if s.Preview || title == "local_host_name" {
		title = i18n.T(c, title)
	}
	return title
}

func (s *State) openHost(id string) {
	if s.Actions != nil && s.Actions.OpenHost != nil {
		s.Actions.OpenHost(id)
		return
	}
	if s.Sample.OpenHost != nil {
		s.Sample.OpenHost(id)
	}
}

// HostButton is the rail's host control, size DIP square: the current
// host's platform mark. With one host and no Remote connections it opens
// that host's monitor; otherwise it opens a menu of hosts, ending with
// Remote connections, to its right. It draws nothing before hosts load.
func (s *State) HostButton(c *ui.Context, size float32) {
	current, ok := s.footerHost()
	if !ok {
		return
	}
	title := s.hostTitle(c, current)
	selected := current.ID == s.SelectedHost
	look := func(b ui.Element) {
		kit.IconLook(c, b, icons.Platform(current.Platform), title, "", size, selected)
		if selected {
			b.AccessSelected(true)
		}
	}
	hosts := s.Data.Workspace.Hosts
	if len(hosts) == 1 && s.ManageHosts == nil {
		b := ui.ButtonBase(c.Key("rail-host"))
		look(b)
		b.OnClick(func() { s.openHost(current.ID) })
		return
	}
	kit.MenuButton(c.Key("rail-host"), "rail-host", look, func(m *kit.Menu) {
		for _, h := range hosts {
			id := h.ID
			if m.Item(s.hostTitle(c, h)).Icon(icons.Platform(h.Platform)).Checked(id == current.ID).Chosen() {
				s.openHost(id)
			}
		}
		if s.ManageHosts != nil {
			m.Separator()
			if m.Item(i18n.T(c, "settings_connections")).Icon(icons.Settings).Chosen() {
				s.ManageHosts()
			}
		}
	}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorBottomStart})
}

// add is a group header's "+" button.
type add struct {
	label     string // i18n key, or the label itself when localized
	run       func()
	localized bool
	menu      []SessionMenuEntry
	extra     func(*ui.Context)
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
					plus.extra(c)
					renderAdd()
				})
				return
			}
			renderAdd()
		}
	}
	group.Draw(c, body)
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
	}, kit.MenuOptions{Fill: true})
}

// limited applies one expansion toggle to the entire group.
func limited[T any](c *ui.Context, s *State, key string, list []T, row func(T)) {
	n, more := Window(len(list), s.more[key])
	for i := range n {
		row(list[i])
	}
	if more {
		p := theme.Of(c)
		label := i18n.T(c, "sidebar_sessions_more")
		if s.more[key] {
			label = i18n.T(c, "sidebar_sessions_less")
		}
		kit.Ghost(c.Key(key+"/more"), label, false).FillWidth().Height(28).PaddingStart(indent).Justify(ui.Start).
			TextColor(p.MutedForeground.Alpha(0.7)).Children(func() {
			ui.Text(c, label).FontSize(14).SingleLine()
		}).OnClick(func() { s.more[key] = !s.more[key] })
	}
}

// project is a project row and, while it is open, its conversations hanging
// from the tree guide. They grow in and out as it opens and closes. Its
// right-click menu is the system's.
func (s *State) project(c *ui.Context, pr *preview.Project) {
	s.DirectoryProject(c, pr, false, nil, func() {
		limited(c, s, pr.Host+"/"+pr.ID, s.projectRows(pr), func(row projectRow) {
			if row.conversation != nil {
				s.conversation(c, row.conversation, rowTree)
			} else {
				s.terminal(c, *row.terminal, row.title)
			}
		})
	})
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
				badge := ui.Text(c, i18n.T(c, "resource_offline")).FontSize(12).TextColor(p.MutedForeground)
				label := i18n.T(c, "resource_offline_action")
				if !pr.LastSyncedAt.IsZero() {
					label = i18n.T(c, "resource_last_synced", "time", pr.LastSyncedAt.Format(time.RFC3339))
				}
				kit.Tooltip(c, badge, label)
			}
			if hovered {
				kit.IconButton(c.Key("new"), icons.Plus, i18n.T(c, "workspace_new_session"), 20, false).TextColor(p.MutedForeground).OnClick(func() { s.newIn(pr) })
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

// projectStatus returns the highest-priority active status across a project's
// non-archived conversations: Waiting takes precedence over Running.
func projectStatus(pr *preview.Project) preview.Status {
	if pr == nil {
		return preview.Idle
	}
	var running bool
	for _, cv := range pr.Conversations {
		if cv == nil || cv.Archived {
			continue
		}
		switch cv.Status {
		case preview.Waiting:
			return preview.Waiting
		case preview.Running:
			running = true
		}
	}
	if running {
		return preview.Running
	}
	return preview.Idle
}

// projectStatusDot draws the project's aggregate active status dot centered
// inside a 14x14 slot so its center aligns with the sidebar header icon
// buttons and the row's hover chevron.
func projectStatusDot(c *ui.Context, pr *preview.Project) string {
	p := theme.Of(c)
	var tone ui.Color
	var label string
	switch projectStatus(pr) {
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

// rowKind is where a conversation row is: its look and what it shows.
type rowKind int

const (
	rowPlain  rowKind = iota // chats without a project
	rowTree                  // under a project, on the tree guide
	rowPinned                // pinned: the project's name, and drags to reorder
	rowAny    rowKind = -1   // use the first visible copy
)

// RowKey keys a session's element among its siblings: its host and its ID,
// since two hosts may list a session of one ID, as one restored from the
// other's backup.
func RowKey(cv *preview.Conversation) any { return rowKey{cv.Node, cv.ID} }

type rowKey struct{ node, id string }

// conversation is a session row: its status, title and age, and on hover a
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
	text := kit.SidebarRowLook(c, b, s.rows.Has(position.key) && !s.SectionShown, cv.Status == preview.Running, editing, indent)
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
	b.TextColor(text).Children(func() {
		if cv.Offline {
			ui.Icon(c, icons.Network).FontSize(12).Label(i18n.T(c, "resource_offline")).TextColor(p.MutedForeground).
				Absolute().Left(guideX - 6).Top(rowHeight/2 - 6).PassThrough()
		} else {
			status(c, cv.Status)
		}
		if editing {
			s.renameTitle(c, cv, text)
		} else {
			name := kit.Level(c, ui.Text(c.Key("title"), title).FontSize(14).SingleLine().Grow(1).Shrink(1), 14, title)
			if !cv.Archived && b.DoubleClicked() && !selectingRows(c.Modifiers()|b.ClickModifiers()) && name.Hovered() {
				s.startRename(cv, kind)
			}
		}
		if s.nonMainWorktree(cv) {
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
			return
		}
		if kind == rowPinned {
			if pr := s.Data.ProjectHolding(cv); pr != nil {
				ui.Text(c, pr.Name).FontSize(12).SingleLine().MaxWidth(80).TextColor(p.MutedForeground)
			}
		}
		if cv.Status != preview.Running {
			now := preview.Now
			if s.Actions != nil {
				now = c.Now()
			}
			ui.Text(c, ageAt(c, cv.Updated, now)).FontSize(12).SingleLine().TextColor(p.MutedForeground.Alpha(0.6))
		}
	})
}

func (s *State) nonMainWorktree(cv *preview.Conversation) bool {
	if project := s.Data.ProjectHolding(cv); project != nil {
		for _, tree := range project.Worktrees {
			if cv.WorktreePath != "" && cv.WorktreePath == tree.Path || cv.WorktreePath == "" && cv.Worktree != "" && cv.Worktree == tree.Branch {
				return !tree.Main
			}
		}
	}
	return false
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

// dragged returns the session a drag carries: a row's on its host, a pane's
// by its ID as the pane itself resolves it.
func (s *State) dragged(d panes.Drag) *preview.Conversation {
	if d.TabKey != nil || d.Target.Kind != panes.Session {
		return nil
	}
	if d.Node != "" {
		return s.Data.FindOn(d.Node, d.Target.ID)
	}
	return s.Data.Find(d.Target.ID)
}

// sessionDrag reports whether source is another session of cv's project
// that is not archived.
func (s *State) sessionDrag(source, cv *preview.Conversation) bool {
	if source == nil || source == cv || source.Archived || source.Node != cv.Node {
		return false
	}
	pr := s.Data.ProjectHolding(cv)
	return pr != nil && pr == s.Data.ProjectHolding(source)
}

// MoveSession moves a project's session before or after another of the
// same project in its manual order.
func (s *State) MoveSession(from, to *preview.Conversation, after bool) {
	pr := s.Data.ProjectHolding(to)
	if from == nil || to == nil || pr == nil || pr != s.Data.ProjectHolding(from) {
		return
	}
	if s.Actions != nil {
		if s.Actions.MoveSession != nil {
			s.Actions.MoveSession(from, to, after)
		}
		return
	}
	if moved, ok := MovePin(pr.Conversations, from, to, after); ok {
		copy(pr.Conversations, moved)
	}
}

// MovePin moves a pinned conversation before or after another, giving the
// pins their new order.
func (s *State) MovePin(source, target *preview.Conversation, after bool) {
	if source == nil || target == nil {
		return
	}
	if s.Actions != nil && s.Actions.MovePin != nil {
		s.Actions.MovePin(source, target, after)
		return
	}
	moved, ok := MovePin(s.pinned(), source, target, after)
	if !ok {
		return
	}
	for i, cv := range moved {
		n := i
		cv.PinOrder = &n
	}
}

// TogglePin pins a conversation at the end of the pinned, or unpins it.
func (s *State) TogglePin(cv *preview.Conversation) {
	if s.Actions != nil && s.Actions.Pin != nil {
		s.Actions.Pin(cv)
		return
	}
	if cv.Pinned {
		cv.Pinned, cv.PinOrder = false, nil
		return
	}
	var orders []*int
	for _, p := range s.pinned() {
		orders = append(orders, p.PinOrder)
	}
	n := NextPinOrder(orders)
	cv.Pinned, cv.PinOrder = true, &n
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

// status puts the conversation's status mark in the 12x12 slot on the
// elbow.
func status(c *ui.Context, st preview.Status) {
	StatusMark(c, st).Absolute().Left(guideX - 6).Top(rowHeight/2 - 6).PassThrough()
}

// StatusMark is a conversation's state in a 12x12 slot, a row's and a
// tab's alike: the loader, in the theme's primary color and named as running, while it runs,
// the status dot in its tone while it waits or is unread, and a small dim
// dot at rest. One that does not run has no loader and asks for no frame.
func StatusMark(c *ui.Context, st preview.Status) ui.Element {
	slot := ui.Box(c).Size(12, 12).Shrink(0).Center()
	switch st {
	case preview.Running:
		slot.Children(func() { kit.LoaderIn(c, 12, theme.Of(c).Primary) })
	case preview.Waiting:
		slot.Children(func() { kit.StatusDot(c, kit.Caution, i18n.T(c, "activity_waiting")) })
	case preview.Unread:
		slot.Children(func() { kit.StatusDot(c, kit.Info, i18n.T(c, "notification_unread")) })
	default:
		// At rest: a small dim dot, so every one has its mark.
		slot.Children(func() { ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(theme.Of(c).MutedForeground.Alpha(0.45)) })
	}
	return slot
}

// ageAt is the short age of sidebar rows: 45s, 12m, 3h, 2d.
func ageAt(c *ui.Context, t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := max(now.Sub(t), 0)
	switch {
	case d < time.Minute:
		return i18n.T(c, "sidebar_age_seconds", "count", int(d.Seconds()))
	case d < time.Hour:
		return i18n.T(c, "sidebar_age_minutes", "count", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.T(c, "sidebar_age_hours", "count", int(d.Hours()))
	}
	return i18n.T(c, "sidebar_age_days", "count", int(d.Hours()/24))
}

// show opens a conversation from the sidebar: it selects it on its host and,
// for the shell, marks that the conversation is to show, also when it is the
// selected one behind a host or project page.
func (s *State) show(cv *preview.Conversation) {
	s.SelectOn(cv.Node, cv.ID)
	s.shown = true
}

// Show opens cv as its row does: selected, and the shell goes back to the
// conversation.
func (s *State) Show(cv *viewmodel.Conversation) { s.show(cv) }

// SelectOn selects session id of host node. An empty node selects by ID
// alone, as setting Selected does.
func (s *State) SelectOn(node, id string) {
	s.Selected, s.selection = id, rowKey{node, id}
}

// SelectedNode is the host Selected was chosen on, empty when it was set by
// ID alone: a later write of another ID to Selected drops the host.
func (s *State) SelectedNode() string {
	if s.selection.id != s.Selected {
		s.selection = rowKey{}
	}
	return s.selection.node
}

// Current is the selected conversation's row: the one on the host it was
// chosen on, or the first of its ID when no host was named. A named host's
// session that is not listed has no row; another host's of its ID is not it.
func (s *State) Current() *viewmodel.Conversation {
	if node := s.SelectedNode(); node != "" {
		return s.Data.FindOn(node, s.Selected)
	}
	return s.Data.Find(s.Selected)
}

// TakeShown reports, once, whether the sidebar opened a conversation since
// the last call.
func (s *State) TakeShown() bool {
	shown := s.shown
	s.shown = false
	return shown
}

// TakeDraft reports, once, whether New session was asked since the last
// call: the shell then puts the focus in the draft's editor, also when the
// page already shows that draft and nothing else changes.
func (s *State) TakeDraft() bool {
	asked := s.asked
	s.asked = false
	return asked
}

// unsent reports whether a conversation is a new one nothing was sent in:
// the reference's single draft. Live, the runtime owns the drafts and keeps
// them out of the sidebar's data, so none of its rows is one.
func (s *State) unsent(cv *preview.Conversation) bool {
	return s.Actions == nil && cv.Title == "" && len(cv.Turns) == 0 && cv.Status == preview.Idle && !cv.Archived
}

// unsentIn returns the unsent conversation of a list, nil for none.
func (s *State) unsentIn(list []*preview.Conversation) *preview.Conversation {
	for _, cv := range list {
		if s.unsent(cv) {
			return cv
		}
	}
	return nil
}

// NewChat opens an empty chat without a project, in memory only: the unsent
// one when there is one, as the reference keeps a single draft, otherwise a
// new one. The button stays enabled over the draft already shown: its click
// puts the focus back in the draft's editor (TakeDraft).
func (s *State) NewChat() {
	s.asked = true
	if cv := s.unsentIn(s.Data.Unassigned); cv != nil {
		s.show(cv)
		return
	}
	s.shown = true
	if s.Actions != nil && s.Actions.NewDraft != nil {
		s.Actions.NewDraft(nil)
		return
	}
	s.created++
	cv := &preview.Conversation{ID: fmt.Sprintf("chat/new-%d", s.created), Updated: preview.Now, Created: 10000 + s.created}
	s.Data.Unassigned = append([]*preview.Conversation{cv}, s.Data.Unassigned...)
	s.Selected = cv.ID
}

// newIn opens an empty conversation in a project, in memory only: its
// unsent one when it has one, otherwise a new one.
func (s *State) newIn(pr *preview.Project) {
	s.asked = true
	if cv := s.unsentIn(pr.Conversations); cv != nil {
		*s.opened("project/" + pr.ID) = true
		s.show(cv)
		return
	}
	s.shown = true
	if s.Actions != nil && s.Actions.NewDraft != nil {
		s.Actions.NewDraft(pr)
		return
	}
	s.created++
	cv := &preview.Conversation{ID: fmt.Sprintf("%s/new-%d", pr.ID, s.created), Updated: preview.Now, Created: 10000 + s.created}
	pr.Conversations = append([]*preview.Conversation{cv}, pr.Conversations...)
	*s.opened("project/" + pr.ID) = true
	s.Selected = cv.ID
}

// NewSession opens an empty conversation in a project, as the project
// menu's New session does.
func (s *State) NewSession(pr *preview.Project) { s.newIn(pr) }

// Title is a conversation's title, or the "New conversation" copy while it
// has none.
func Title(c *ui.Context, cv *preview.Conversation) string {
	if cv.Title == "" {
		return i18n.T(c, "conversation")
	}
	return cv.Title
}
