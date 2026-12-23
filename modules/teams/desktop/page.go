package desktop

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Teams, MaxWidth: 1072,
		OpenEditor: func(m *settings.Model, kind, id string) bool { return pageFor(m).openRosterEditor(kind, id) },
		Group:      "settings_group_ai",
		Icon:       icons.Users,
		Order:      140,
		HeadingActions: func(c *ui.Context, s *settings.State) {
			counts := ui.NewMemo(func() [2]int {
				settings.Title(c, s)
				pageFor(s.Model).observe()
				return [2]int{len(s.Roles), len(s.Teams)}
			})
			ui.Dynamic(func() {
				n := counts.Get()
				ui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
					settings.HeadingCount(c, i18n.T(c, "teams_roles"), n[0])
					settings.HeadingCount(c, i18n.T(c, "teams_groups"), n[1])
				})
			})
		},
		Render: func(c *ui.Context, s *settings.State) {
			m := pageFor(s.Model)
			// Title observes the settings model revision, including host snapshots.
			m.observeModel = func() { settings.Title(c, s) }
			m.render(c, s.Floating == nil)
		},
		EditorOpen: func(model *settings.Model) bool {
			m := pageFor(model)
			m.observe()
			return m.dialogsOpen()
		},
		Dialogs: func(c *ui.Context, model *settings.Model) bool {
			m := pageFor(model)
			m.dialogs(c)
			return m.dialogsOpen()
		},
	}
}

type page struct {
	observeModel func()
	*settings.Model
	*pageState
}

type pageState struct {
	revision *ui.Signal[uint64]
	tab      int
	grid     [2]bool
	query    [2]string
	*editors
}

const (
	tabBots   = 0
	tabGroups = 1
)

type botSkillInstallState struct {
	open          bool
	tab           int // 0 global, 1 market
	query         string
	sourceID      string
	sourcesLoaded bool
	loaded        bool
	loading       bool
	failed        bool
	loadedQuery   string
	loadedSource  string
	results       []viewmodel.Skill
	cancel        context.CancelFunc
	pending       map[string]bool
}

func (st *botSkillInstallState) stop() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.loading = false
}

type editors struct {
	openTemplates   bool
	teamEdit        teamEditor
	roleEdit        roleEditor
	botSkillInstall botSkillInstallState
	teamRemoving    string
	roleRemoving    string
	teamDeleting    string
	roleDeleting    string
}

func pageFor(m *settings.Model) *page {
	state, ok := m.TeamPageState.(*pageState)
	if !ok {
		state = &pageState{revision: ui.NewSignal(uint64(0)), editors: &editors{}, grid: [2]bool{true, true}}
		m.TeamPageState = state
	}
	return &page{Model: m, pageState: state}
}

// CloseDialogs detaches the previous Node's drafts from pending callbacks.
func (s *pageState) CloseDialogs() {
	if s.editors != nil {
		s.editors.botSkillInstall.stop()
	}
	s.editors = &editors{}
	s.changed()
}

// teamEditor edits a team: the Default team (default), a new one
// (team.ID == "") or a saved one.
type teamEditor struct {
	open            bool
	def             bool
	hadGroupLead    bool
	seededLeadModel bool
	team            viewmodel.Team
	pending, locked bool
	request         *bool
}

// roleEditor edits a role, a new one when role.ID == "".
type roleEditor struct {
	open            bool
	role            viewmodel.Role
	pending, locked bool
	request         *bool
	skillSession    *bool
}

// Only the initiating draft may advance to a confirmed skill write. Roster
// events can include other clients' changes and are not acknowledgements.
func (m *page) skillResult(finish func()) settings.RoleSkillDone {
	e := &m.roleEdit
	if e.skillSession == nil {
		e.skillSession = new(bool)
	}
	session, id, base := e.skillSession, e.role.ID, e.role.Revision
	return func(outcome kit.Outcome, saved viewmodel.Role) {
		if e != &m.roleEdit || !e.open || e.skillSession != session || e.role.ID != id {
			return
		}
		if finish != nil {
			finish()
		}
		if outcome == kit.Done && saved.ID == id && e.role.Revision == base && saved.Revision == base+1 {
			e.role.Revision, e.role.BotSkills = saved.Revision, saved.BotSkills
		}
		m.changed()
	}
}

func (m *page) roleChannelModel(id string) (string, *viewmodel.ChannelModel) {
	channelID, modelID, ok := strings.Cut(id, "/")
	if !ok {
		return "", nil
	}
	for _, ch := range m.TeamChannels {
		if !ch.Enabled || ch.ID != channelID {
			continue
		}
		for i := range ch.Models {
			if ch.Models[i].ID == modelID {
				return ch.Name, &ch.Models[i]
			}
		}
	}
	return "", nil
}

func (m *page) modelSummary(c *ui.Context, id, follow string) string {
	if id == "" {
		return i18n.T(c, follow)
	}
	if name, model := m.roleChannelModel(id); model != nil {
		return name + " / " + model.Name
	}
	return id
}

func roleCount(c *ui.Context, n int) string {
	if n == 1 {
		return i18n.T(c, "team_role_one")
	}
	return i18n.T(c, "team_role_count", "count", n)
}

func (m *page) role(id string) *viewmodel.Role {
	for i := range m.Roles {
		if m.Roles[i].ID == id {
			return &m.Roles[i]
		}
	}
	return nil
}

func cloneTeamView(tm viewmodel.Team) viewmodel.Team {
	x := tm
	x.Members = slices.Clone(tm.Members)
	if tm.Features != nil {
		x.Features = maps.Clone(tm.Features)
	}
	if len(tm.MemberModels) > 0 {
		x.MemberModels = make(map[string]viewmodel.TeamMemberModel, len(tm.MemberModels))
		for id, mm := range tm.MemberModels {
			cloned := mm
			if mm.Features != nil {
				cloned.Features = maps.Clone(mm.Features)
			}
			x.MemberModels[id] = cloned
		}
	}
	return x
}

func seedGroupLeadModel(e *teamEditor) {
	if e.hadGroupLead || e.seededLeadModel || e.team.GroupLead == "" || e.team.Lead == "" {
		return
	}
	if e.team.MemberModels[e.team.GroupLead].Model == "" {
		if e.team.MemberModels == nil {
			e.team.MemberModels = map[string]viewmodel.TeamMemberModel{}
		}
		e.team.MemberModels[e.team.GroupLead] = viewmodel.TeamMemberModel{
			Model:    e.team.Lead,
			Effort:   e.team.Effort,
			Features: maps.Clone(e.team.Features),
		}
	}
	e.seededLeadModel = true
}

func (m *page) openRosterEditor(kind, id string) bool {
	previous := m.editors
	defer func() {
		if m.editors != previous {
			m.changed()
		}
	}()
	switch kind {
	case "templates":
		if id != "" {
			return false
		}
		m.CloseDialogs()
		m.tab, m.openTemplates = tabGroups, true
	case "market-bots":
		if id != "" {
			return false
		}
		m.CloseDialogs()
		if m.TeamActions != nil && m.TeamActions.OpenMarketBots != nil {
			m.TeamActions.OpenMarketBots()
			return true
		}
		return false
	case "bot":
		bot := viewmodel.Role{}
		if id != "" {
			r := m.role(id)
			if r == nil || r.ConfigurationReadOnly {
				return false
			}
			bot = *r
		}
		if m.roleEdit.open && m.roleEdit.role.ID == id {
			return true
		}
		m.CloseDialogs()
		m.tab, m.roleEdit = tabBots, roleEditor{open: true, role: bot}
	case "squad", "group":
		squad := viewmodel.Team{}
		if id != "" {
			t := m.team(id)
			if t == nil || t.ConfigurationReadOnly {
				return false
			}
			squad = cloneTeamView(*t)
		} else {
			squad.DraftID = protocol.NewTeamID().String()
		}
		if m.teamEdit.open && m.teamEdit.team.ID == id && !m.teamEdit.def {
			return true
		}
		m.CloseDialogs()
		m.tab, m.teamEdit = tabGroups, teamEditor{open: true, hadGroupLead: squad.GroupLead != "", team: squad}
	case "delete-bot":
		if id == "" {
			return false
		}
		r := m.role(id)
		if r == nil || r.ConfigurationReadOnly {
			return false
		}
		m.CloseDialogs()
		m.tab, m.roleRemoving = tabBots, id
	case "delete-squad", "delete-group":
		if id == "" {
			return false
		}
		t := m.team(id)
		if t == nil || t.ConfigurationReadOnly {
			return false
		}
		m.CloseDialogs()
		m.tab, m.teamRemoving = tabGroups, id
	default:
		return false
	}
	return true
}

func (s *pageState) changed() { s.revision.Set(s.revision.Peek() + 1) }
func (m *page) observe() {
	m.revision.Get()
	if m.observeModel != nil {
		m.observeModel()
	}
}

func (m *page) render(c *ui.Context, showDialogs bool) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	type toolbar struct {
		tab   int
		empty bool
	}
	ui.Column().Key("teams").Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		bar := ui.NewMemo(func() toolbar {
			m.observe()
			return toolbar{m.tab, m.tab == tabBots && len(m.Roles) == 0 || m.tab == tabGroups && len(m.Teams) == 0}
		})
		ui.Dynamic(func() {
			state := bar.Get()
			ui.Row().Key("bar").Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				kit.Segmented(c, "tabs", draftSignal(&m.tab, m.changed), []string{t("teams_roles"), t("teams_groups")}, kit.SegmentedProps{}).Label(t("settings_teams"))
				ui.Spacer()
				if state.empty {
					return
				}
				ui.SearchField(draftSignal(&m.query[m.tab], m.changed)).Key(m.tab).Placeholder(t("settings_search")).Label(t("settings_search")).Style(style.Width(186))
				kit.CatalogView(c, draftSignal(&m.grid[m.tab], m.changed))
				if state.tab == tabBots {
					ui.Row().Key("bot-actions").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						kit.Secondary(c, t("role_browse_market")).Key("market-bots").OnClick(func() {
							if m.TeamActions != nil && m.TeamActions.OpenMarketBots != nil {
								m.TeamActions.OpenMarketBots()
								return
							}
							kit.PreviewNotice(c)
						})
						settings.IconButton(c, "new", icons.Plus, t("role_new"), true, false).OnClick(func() {
							m.roleEdit = roleEditor{open: true}
							m.changed()
						})
					})
					return
				}
				settings.IconButton(c, "new", icons.Plus, t("team_new"), true, false).OnClick(func() {
					m.teamEdit = teamEditor{open: true, team: viewmodel.Team{DraftID: protocol.NewTeamID().String()}}
					m.changed()
				})
			})
		})
		ui.Dynamic(func() {
			active := bar.Get()
			if active.tab == tabBots {
				if active.empty {
					kit.Result(c, kit.ResultProps{Icon: icons.Bot, Title: t("teams_roles_empty"), Card: true, Extra: func() {
						ui.Row().Key("empty-bot-actions").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							kit.PrimaryBusy(c, t("role_browse_market"), false, false).Key("market-bots").OnClick(func() {
								if m.TeamActions != nil && m.TeamActions.OpenMarketBots != nil {
									m.TeamActions.OpenMarketBots()
									return
								}
								kit.PreviewNotice(c)
							})
							kit.Secondary(c, t("role_new")).Key("new-bot").OnClick(func() { m.roleEdit = roleEditor{open: true}; m.changed() })
						})
					}})
				} else {
					roleRows(c, m)
				}
			} else if active.empty {
				kit.Result(c, kit.ResultProps{Icon: icons.Users, Title: t("teams_groups_empty"), Card: true, Extra: func() {
					kit.PrimaryBusy(c, t("team_new"), false, false).Key("new-group").OnClick(func() {
						m.teamEdit = teamEditor{open: true, team: viewmodel.Team{DraftID: protocol.NewTeamID().String()}}
						m.changed()
					})
				}})
			} else {
				teamRows(c, m)
			}
		})
	})
	if showDialogs {
		m.dialogs(c)
	}
}

func (m *page) dialogsOpen() bool {
	return m.teamEdit.open || m.roleEdit.open || m.teamRemoving != "" || m.roleRemoving != "" || m.teamDeleting != "" || m.roleDeleting != ""
}

// dialogs are the page's open editors and delete confirmations. The page
// draws them over its list; opened from elsewhere (openRosterEditor), they
// float over the window's current page alone.
func (m *page) dialogs(c *ui.Context) {
	ui.OnCleanup(func() { m.botSkillInstall.stop() })
	ui.Dynamic(func() { m.revision.Get(); m.renderDialogs(c) })
}

func (m *page) renderDialogs(c *ui.Context) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	teamDialog(c, m)
	roleDialog(c, m)
	drafts := m.editors
	if tm := m.team(drafts.teamRemoving); tm != nil {
		open := true
		settings.Confirm(c, "delete-team", &open, t("team_delete"), t("team_delete_prompt", "name", tm.Name), t("settings_delete"), func(answer bool) {
			defer m.changed()
			if answer {
				if m.Live && m.TeamActions != nil {
					// The editor it was deleted from closes; one opened since for
					// another team keeps its draft.
					id := tm.ID
					if drafts.teamDeleting != id {
						drafts.teamDeleting = id
						if drafts.teamEdit.open && drafts.teamEdit.team.ID == id {
							drafts.teamEdit.pending = true
						}
						m.TeamActions.RemoveTeam(*tm, func(outcome kit.Outcome) {
							defer m.changed()
							if drafts.teamDeleting == id {
								drafts.teamDeleting = ""
							}
							if drafts.teamEdit.team.ID == id {
								drafts.teamEdit.pending = false
							}
							if outcome != kit.Done {
								return
							}
							if drafts.teamEdit.team.ID == id {
								drafts.teamEdit.open = false
							}
							if drafts.teamRemoving == id {
								drafts.teamRemoving = ""
							}
							if m.editors == drafts {
								m.Teams = slices.DeleteFunc(m.Teams, func(x viewmodel.Team) bool { return x.ID == id })
							}
						})
					}
				} else {
					m.Teams = slices.DeleteFunc(m.Teams, func(x viewmodel.Team) bool { return x.ID == tm.ID })
					if drafts.teamEdit.team.ID == tm.ID {
						drafts.teamEdit.open = false
					}
					kit.Toast(c, kit.Done, t("team_deleted"))
				}
			}
			drafts.teamRemoving = ""
		})
	}
	if r := m.role(drafts.roleRemoving); r != nil {
		open := true
		settings.Confirm(c, "delete-role", &open, t("settings_delete"), t("teams_role_delete_prompt", "name", r.Name), t("settings_delete"), func(answer bool) {
			defer m.changed()
			if answer {
				if m.Live && m.TeamActions != nil {
					id := r.ID
					if drafts.roleDeleting != id {
						drafts.roleDeleting = id
						if drafts.roleEdit.open && drafts.roleEdit.role.ID == id {
							drafts.roleEdit.pending = true
						}
						m.TeamActions.RemoveRole(*r, func(outcome kit.Outcome) {
							defer m.changed()
							if drafts.roleDeleting == id {
								drafts.roleDeleting = ""
							}
							if drafts.roleEdit.role.ID == id {
								drafts.roleEdit.pending = false
							}
							if outcome != kit.Done {
								return
							}
							if drafts.roleEdit.role.ID == id {
								drafts.roleEdit.open = false
							}
							if drafts.roleRemoving == id {
								drafts.roleRemoving = ""
							}
							if m.editors == drafts {
								m.Roles = slices.DeleteFunc(m.Roles, func(x viewmodel.Role) bool { return x.ID == id })
								for i := range m.Teams {
									m.Teams[i].Members = slices.DeleteFunc(m.Teams[i].Members, func(member string) bool { return member == id })
									if m.Teams[i].GroupLead == id {
										m.Teams[i].GroupLead = ""
									}
									delete(m.Teams[i].MemberModels, id)
								}
							}
						})
					}
				} else {
					m.Roles = slices.DeleteFunc(m.Roles, func(x viewmodel.Role) bool { return x.ID == r.ID })
					for i := range m.Teams {
						m.Teams[i].Members = slices.DeleteFunc(m.Teams[i].Members, func(id string) bool { return id == r.ID })
						if m.Teams[i].GroupLead == r.ID {
							m.Teams[i].GroupLead = ""
						}
						delete(m.Teams[i].MemberModels, r.ID)
					}
					if drafts.roleEdit.role.ID == r.ID {
						drafts.roleEdit.open = false
					}
					kit.Toast(c, kit.Done, t("teams_role_deleted"))
				}
			}
			drafts.roleRemoving = ""
		})
	}
}

func (m *page) team(id string) *viewmodel.Team {
	for i := range m.Teams {
		if id != "" && m.Teams[i].ID == id {
			return &m.Teams[i]
		}
	}
	return nil
}

func (m *page) matches(fields ...string) bool {
	q := strings.ToLower(strings.TrimSpace(m.query[m.tab]))
	return q == "" || strings.Contains(strings.ToLower(strings.Join(fields, " ")), q)
}

// Keep editor revisions and non-visible drafts out of the card subscription.
// Actions look up the live record by ID when the user activates them.
type rosterDisplay struct {
	id, name, description, avatar   string
	channel, model, effort, summary string
	skills                          int
	busy, readOnly                  bool
}

type rosterCard struct {
	rosterDisplay
	faces []string
}

type rosterList struct {
	order []string
	cards map[string]rosterCard
}

func (m *page) roster(c *ui.Context, icon *ui.SVG, list func() rosterList, draw func(rosterCard)) {
	items := ui.NewMemoFunc(func() rosterList { m.observe(); return list() }, nil)
	order := ui.NewMemoFunc(func() []string { return items.Get().order }, slices.Equal[[]string])
	type layout struct{ empty, grid bool }
	view := ui.NewMemo(func() layout { m.observe(); return layout{len(order.Get()) == 0, m.grid[m.tab]} })
	ui.Dynamic(func() {
		v := view.Get()
		if v.empty {
			kit.Result(c, kit.ResultProps{Icon: icon, Title: i18n.T(c, "directory_no_matches")})
			return
		}
		rows := func() {
			ui.For(order.Get, func(id string) string { return id }, func(id string) {
				card := ui.NewMemoFunc(func() rosterCard { return items.Get().cards[id] }, func(a, b rosterCard) bool {
					return a.rosterDisplay == b.rosterDisplay && slices.Equal(a.faces, b.faces)
				})
				ui.Dynamic(func() { draw(card.Get()) })
			})
		}
		el := ui.Column().Key("roster").Style(style.Width(style.Fill))
		el.Children(func() {
			if v.grid {
				kit.ResponsiveCatalogGrid(c, el, rows)
			} else {
				kit.Card(c, rows)
			}
		})
	})
}

func (m *page) rosterItem(c *ui.Context, id, name, desc string, tags []string, avatar func(float32), details func(), open, actions func()) {
	p := theme.Of(c)
	if !m.grid[m.tab] {
		kit.Entry(c, id, func() {
			row := kit.MediaRecord(c, name, func() { avatar(kit.TileSize) }, func() { kit.Tags(c, tags...) }, details)
			if open != nil {
				row.Style(style.Cursor(style.CursorPointer)).OnClick(open)
			}
		}, nil, actions)
		return
	}
	card := kit.SettingsCard(c, ui.Column().Key(id).Style(style.Padding(18), style.Gap(12)))
	card.Children(func() {
		if open != nil {
			ui.ButtonBase().Key("edit").Label(name).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Cursor(style.CursorPointer)).OnClick(open)
		}
		ui.Row().PassThrough(true).Style(style.ZIndex(1), style.Align(style.Start), style.Width(style.Fill)).Children(func() {
			ui.Row().IgnoreInput(true).Children(func() { avatar(56) })
			ui.Spacer()
			actions()
		})
		ui.Column().IgnoreInput(true).Style(style.Gap(5), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(name).Style(style.FontSize(17), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
				ui.Row().Style(style.MaxWidth(style.Percent(53))).Style(style.Overflow(style.ClipX)).Children(func() { kit.Tags(c, tags...) })
			})
			ui.Text(desc).Style(style.Height(22), style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.MutedForeground))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Separator()))
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).IgnoreInput(true).Children(details)
	})
}

// teamRows lists saved groups with member portraits and a unified vertical menu.
func teamRows(c *ui.Context, m *page) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	m.roster(c, icons.Users, func() rosterList {
		list := rosterList{cards: make(map[string]rosterCard, len(m.Teams))}
		members := make(map[string]*viewmodel.Role, len(m.Roles))
		for i := range m.Roles {
			r := &m.Roles[i]
			members[r.ID] = r
		}
		for _, tm := range m.Teams {
			if !m.matches(tm.Name, tm.Description, tm.Key) {
				continue
			}
			d := rosterDisplay{id: tm.ID, name: tm.Name, description: tm.Description, busy: m.teamDeleting == tm.ID, readOnly: tm.ConfigurationReadOnly}
			var faces, names []string
			for _, id := range tm.Members {
				if r := members[id]; r != nil {
					faces = append(faces, kit.MemberAvatar(r.ID, r.Avatar))
					if tm.Description == "" {
						names = append(names, r.Name)
					}
				}
			}
			if d.description == "" {
				d.description = roleCount(c, len(tm.Members))
			}
			d.summary = d.description
			if m.grid[m.tab] {
				d.summary = roleCount(c, len(tm.Members))
				if tm.Description == "" {
					d.description = strings.Join(names, ", ")
				}
			}
			list.order = append(list.order, tm.ID)
			list.cards[tm.ID] = rosterCard{d, faces}
		}
		return list
	}, func(tm rosterCard) {
		busy := tm.busy
		var tags []string
		if tm.readOnly {
			tags = append(tags, t("configuration_follow_from_source"))
		}
		open := func() {
			if tm.readOnly || busy {
				return
			}
			live := m.team(tm.id)
			if live == nil {
				return
			}
			x := cloneTeamView(*live)
			m.teamEdit = teamEditor{open: true, hadGroupLead: x.GroupLead != "", team: x}
			m.changed()
		}
		var edit func()
		if !tm.readOnly && !busy {
			edit = open
		}
		m.rosterItem(c, tm.id, tm.name, tm.description, tags, func(size float32) { kit.SquadAvatar(c, tm.id, tm.faces, size) }, func() {
			if m.grid[m.tab] {
				ui.Icon(icons.Users).Style(style.FontSize(16), style.TextColor(theme.Of(c).MutedForeground))
			}
			ui.Text(tm.summary).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		}, edit, func() {
			if busy {
				kit.BusyAction(c, tm.name).Key("busy")
				return
			}
			edit, duplicate, remove := t("settings_edit"), t("team_duplicate"), t("team_delete")
			kit.MenuButton(c, "team-menu-"+tm.id, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
			}, func(menu *kit.Menu) {
				if menu.Item(edit).Icon(icons.Pencil).Disabled(tm.readOnly).Chosen() {
					open()
				}
				if menu.Item(duplicate).Icon(icons.Copy).Disabled(tm.readOnly).Chosen() {
					live := m.team(tm.id)
					if live == nil {
						return
					}
					x := cloneTeamView(*live)
					x.ID, x.DraftID, x.Key, x.Name, x.Revision = "", protocol.NewTeamID().String(), "", t("team_copy_name", "name", x.Name), 0
					m.teamEdit = teamEditor{open: true, team: x}
					m.changed()
				}
				menu.Separator()
				if menu.Item(remove).Icon(icons.Trash).Danger().Disabled(tm.readOnly).Chosen() {
					m.teamRemoving = tm.id
					m.changed()
				}
			}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd}).Key("menu")
		})
	})
}

// Keep the stored identifiers visible when a channel is no longer available.
func (m *page) roleModelDetails(c *ui.Context, r viewmodel.Role) (channel, name, effort string) {
	if r.Model == "" {
		return "", i18n.T(c, "role_inherit"), ""
	}
	channel, name, ok := strings.Cut(r.Model, "/")
	if !ok || name == "" {
		return "", r.Model, r.Effort
	}
	effort = r.Effort
	if label, model := m.roleChannelModel(r.Model); model != nil {
		if label != "" {
			channel = label
		}
		if model.Name != "" {
			name = model.Name
		}
		if effort == "" && len(model.Efforts) > 0 {
			effort = i18n.T(c, "role_effort_inherit")
		}
	}
	return channel, name, effort
}

// roleRows lists each Bot with its model and a unified vertical menu.
func roleRows(c *ui.Context, m *page) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	m.roster(c, icons.Bot, func() rosterList {
		m.ObserveTeamCatalog()
		list := rosterList{cards: make(map[string]rosterCard, len(m.Roles))}
		for _, r := range m.Roles {
			channel, model, effort := m.roleModelDetails(c, r)
			if !m.matches(r.Name, r.Description, r.Key, channel, model) {
				continue
			}
			desc := r.Description
			if desc == "" {
				desc = r.Key
			}
			list.order = append(list.order, r.ID)
			list.cards[r.ID] = rosterCard{rosterDisplay: rosterDisplay{id: r.ID, name: r.Name, description: desc, avatar: r.Avatar,
				channel: channel, model: model, effort: effort, skills: len(r.BotSkills), busy: m.roleDeleting == r.ID, readOnly: r.ConfigurationReadOnly}}
		}
		return list
	}, func(r rosterCard) {
		p := theme.Of(c)
		busy := r.busy
		channel, model, effort := r.channel, r.model, r.effort
		tags := []string{channel}
		if r.skills > 0 && !m.grid[m.tab] {
			tags = append(tags, t("market_bot_skills_count", "count", r.skills))
		}
		if r.readOnly {
			tags = append(tags, t("configuration_follow_from_source"))
		}
		open := func() {
			if r.readOnly || busy {
				return
			}
			live := m.role(r.id)
			if live == nil {
				return
			}
			m.roleEdit = roleEditor{open: true, role: *live}
			m.changed()
		}
		var edit func()
		if !r.readOnly && !busy {
			edit = open
		}
		m.rosterItem(c, r.id, r.name, r.description, tags, func(size float32) { kit.RoleAvatar(c, r.id, r.avatar, size) }, func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				if m.grid[m.tab] {
					ui.Icon(icons.Cpu).Style(style.FontSize(16), style.TextColor(p.MutedForeground))
				}
				ui.Text(model).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				if effort != "" {
					ui.Text(effort).Style(style.FontSize(kit.RowFont), style.TextColor(p.SecondaryInk()), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(32)))
				}
				if m.grid[m.tab] && r.skills > 0 {
					kit.Badge(c, t("market_bot_skills_count", "count", r.skills), kit.Neutral)
				}
			})
		}, edit, func() {
			if busy {
				kit.BusyAction(c, r.name).Key("busy")
				return
			}
			edit, remove := t("settings_edit"), t("settings_delete")
			kit.MenuButton(c, "role-menu-"+r.id, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
			}, func(menu *kit.Menu) {
				if menu.Item(edit).Icon(icons.Pencil).Disabled(r.readOnly).Chosen() {
					open()
				}
				menu.Separator()
				if menu.Item(remove).Icon(icons.Trash).Danger().Disabled(r.readOnly).Chosen() {
					m.roleRemoving = r.id
					m.changed()
				}
			}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd}).Key("menu")
		})
	})
}

// modelField is the model select of "" (labeled follow) and the channels'
// models, its efforts after Auto beside them in its popover, with one
// select per feature the model declares after it. Another model starts
// from Auto. A feature follows (Auto, features nil), is off (absent from
// the map) or takes one of its options.
func featureSpeed(features map[string]string) string {
	if features == nil {
		return ""
	}
	if v := features["speed"]; v != "" {
		return v
	}
	return "off"
}

func setFeatureSpeed(features *map[string]string, speed string) {
	if speed == "" {
		*features = nil
		return
	}
	next := maps.Clone(*features)
	if next == nil {
		next = map[string]string{}
	}
	if speed == "off" {
		delete(next, "speed")
	} else {
		next["speed"] = speed
	}
	*features = next
}

func hasNonSpeedFeatures(features []viewmodel.ModelFeature) bool {
	for _, f := range features {
		if f.ID != "speed" {
			return true
		}
	}
	return false
}

func modelField(c *ui.Context, m *page, key, label, follow string, model, effort *string, features *map[string]string) {
	kit.Field(c, key, label, "", func() {
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			revision := ui.NewSignal(uint64(0))
			refresh := func() { revision.Set(revision.Peek() + 1) }
			kit.ModelSelectBound(c, func() kit.ModelSelectProps {
				revision.Get()
				m.ObserveTeamCatalog()
				return kit.ModelSelectProps{Label: label, None: i18n.T(c, follow), Models: m.TeamModelOptions,
					Model: *model, Effort: *effort, AutoEffort: i18n.T(c, "role_effort_inherit"),
					Speed: featureSpeed(*features), AutoSpeed: i18n.T(c, "role_effort_inherit"),
					Hooks: m.ModelPickerHooks, Placement: "settings",
					OnSpeedChange: func(speed string) {
						setFeatureSpeed(features, speed)
						refresh()
					},
					OnChange: func(id, level string) {
						if id != *model {
							level, *features = "", nil
						}
						*model, *effort = id, level
						refresh()
					}}
			}).Key("model").Style(style.Grow(1))
			ui.Dynamic(func() {
				revision.Get()
				m.ObserveTeamCatalog()
				_, selected := m.roleChannelModel(*model)
				if selected == nil || !hasNonSpeedFeatures(selected.Features) {
					return
				}
				renderModelFeaturePickers(c, features, selected, refresh)
			})
		})
	})
}

func renderModelFeaturePickers(c *ui.Context, features *map[string]string, selected *viewmodel.ChannelModel, changed ...func()) {
	if selected == nil || len(selected.Features) == 0 {
		return
	}
	for _, f := range selected.Features {
		if f.ID == "speed" {
			continue
		}
		shown := []string{i18n.T(c, "role_effort_inherit"), i18n.T(c, "composer_feature_off")}
		at := 0
		if *features != nil {
			at = 1
		}
		for i, o := range f.Options {
			name := o.Name
			if f.ID == "speed" && o.ID == "fast" {
				name = i18n.T(c, "composer_feature_fast")
			}
			shown = append(shown, name)
			if *features != nil && (*features)[f.ID] == o.ID {
				at = i + 2
			}
		}
		settings.Pick(c, "feature-"+f.ID, f.Name, &at, shown, false).Style(style.Width(140)).OnChange(func() {
			switch at {
			case 0:
				*features = nil
			default:
				set := maps.Clone(*features)
				if set == nil {
					set = map[string]string{}
				}
				delete(set, f.ID)
				if at > 1 {
					set[f.ID] = f.Options[at-2].ID
				}
				*features = set
			}
			for _, fn := range changed {
				fn()
			}
		})
	}
}

// teamDialog is teams/editor: name, description, the squad's model and
// optional instructions, and the members, whom the squad assigns by their
// descriptions; the Default team only shows its members. Its footer
// duplicates, deletes, cancels and saves.
func teamDialog(c *ui.Context, m *page) {
	e := &m.teamEdit
	if !e.open {
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("team_edit")
	if e.team.ID == "" && !e.def {
		title = t("team_new")
	}
	mark := func() {
		var faces []string
		for _, id := range e.team.Members {
			if role := m.role(id); role != nil {
				faces = append(faces, kit.MemberAvatar(role.ID, role.Avatar))
			}
		}
		kit.SquadAvatar(c, e.team.ID, faces, 48)
	}
	fields := func() {
		ui.Column().Key("fields").Style(style.Width(style.Fill), style.Gap(16)).Disabled(e.pending || e.locked).Children(func() {
			if e.def {
				ui.Text(t("team_default_description")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
			} else {
				kit.Field(c, "name", t("settings_name"), "", func() {
					ui.TextInput(draftSignal(&e.team.Name)).Key("input").Label(t("settings_name")).Placeholder(t("form_name_hint")).Style(style.Width(style.Fill))
				})
				kit.Field(c, "description", t("teams_description"), "", func() {
					ui.TextInput(draftSignal(&e.team.Description)).Key("input").Label(t("teams_description")).Placeholder(t("teams_description")).Style(style.Width(style.Fill))
				})
				kit.Field(c, "instructions", t("team_lead_instructions"), t("team_instructions_hint"), func() {
					ui.TextArea(draftSignal(&e.team.Instructions)).Key("input").Label(t("team_lead_instructions")).Style(style.Width(style.Fill), style.MinHeight(80))
				})
				var candidateRoles []*viewmodel.Role
				candidates := e.team.Members
				if len(candidates) == 0 {
					for _, r := range m.Roles {
						candidates = append(candidates, r.ID)
					}
				}
				for _, id := range candidates {
					if r := m.role(id); r != nil {
						candidateRoles = append(candidateRoles, r)
					}
				}
				leadRole := m.role(e.team.GroupLead)
				kit.Field(c, "coordinator", t("team_group_lead"), "", func() {
					const menuID = "teams-group-lead-pick"
					kit.MenuButton(c, menuID, func(b ui.Element) {
						p := theme.Of(c)
						disabled := len(candidateRoles) == 0
						open := func() bool { return kit.MenuOpen(c, menuID) }
						b.Label(t("team_group_lead")).Style(style.Width(style.Fill), style.Height(32), style.PaddingX(10), style.Gap(8), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Input), style.Background(p.Surface), style.Align(style.Center)).Disabled(disabled)
						if !disabled {
							b.Style(style.When(open, style.Background(p.Hover)), style.Hover(style.Background(p.Hover)), style.Pressed(style.Background(p.Hover)))
						}
						b.Children(func() {
							if leadRole != nil {
								kit.RoleAvatar(c, leadRole.ID, leadRole.Avatar, 20)
								ui.Text(leadRole.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
							} else {
								ui.Text(t("team_group_lead_none")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
							}
							ui.Dynamic(func() {
								chevron := icons.ChevronDown
								if open() {
									chevron = icons.ChevronUp
								}
								ui.Icon(chevron).Style(style.FontSize(14), style.Shrink(0), style.TextColor(p.MutedForeground))
							})
						})
					}, func(menu *kit.Menu) {
						if menu.Item(t("team_group_lead_none")).Checked(e.team.GroupLead == "").Chosen() {
							e.team.GroupLead = ""
							m.changed()
						}
						if len(candidateRoles) > 0 {
							menu.Separator()
						}
						for _, role := range candidateRoles {
							r := role
							if menu.Item(r.Name).Mark(func() { kit.RoleAvatar(c, r.ID, r.Avatar, kit.MenuMark) }).Checked(e.team.GroupLead == r.ID).Chosen() {
								defer m.changed()
								e.team.GroupLead = r.ID
								if !slices.Contains(e.team.Members, r.ID) {
									e.team.Members = append(e.team.Members, r.ID)
								}
								seedGroupLeadModel(e)
							}
						}
					}, kit.MenuOptions{MaxHeight: 320, Match: true}).Key("coordinator-pick")
				})
			}

		})
	}
	membersForm := func() {
		ui.Column().Key("members-form").Style(style.Width(style.Fill), style.Gap(16)).Disabled(e.pending || e.locked).Children(func() {
			members := e.team.Members
			settings.ModalList(c, "members", t("team_members"), "", t("team_members_empty"), len(members), func() {
				for i, id := range members {
					r := m.role(id)
					if r == nil {
						continue
					}
					sub := r.Description
					if e.def {
						sub = m.modelSummary(c, r.Model, "teams_follow_lead")
					}
					row := settings.ListRow{Subtitle: sub, Leading: func() { kit.RoleAvatar(c, r.ID, r.Avatar, 28) }}
					if id == e.team.GroupLead {
						row.Tags = append(row.Tags, t("team_group_lead"))
					}
					if !e.def {
						row.Remove, row.RemoveLabel = func() { removeSquadMember(&e.team, i); m.changed() }, t("team_member_remove")
						row.Trailing = func() {
							kit.ModelSelectBound(c, func() kit.ModelSelectProps {
								m.ObserveTeamCatalog()
								mm := e.team.MemberModels[id]
								return kit.ModelSelectProps{
									Label:      r.Name + " " + t("teams_model"),
									None:       t("team_group_member_inherit"),
									Models:     m.TeamModelOptions,
									Model:      mm.Model,
									Effort:     mm.Effort,
									AutoEffort: t("role_effort_inherit"),
									Speed:      featureSpeed(mm.Features),
									AutoSpeed:  t("role_effort_inherit"),
									Hooks:      m.ModelPickerHooks,
									Placement:  "settings",
									OnSpeedChange: func(speed string) {
										next := e.team.MemberModels[id]
										if next.Model == "" {
											return
										}
										setFeatureSpeed(&next.Features, speed)
										if e.team.MemberModels == nil {
											e.team.MemberModels = map[string]viewmodel.TeamMemberModel{}
										}
										e.team.MemberModels[id] = next
										m.changed()
									},
									OnChange: func(modelID, level string) {
										next := e.team.MemberModels[id]
										if modelID == "" {
											if len(e.team.MemberModels) > 0 {
												delete(e.team.MemberModels, id)
												m.changed()
											}
											return
										}
										if modelID != next.Model {
											level, next.Features = "", nil
										}
										next.Model, next.Effort = modelID, level
										if e.team.MemberModels == nil {
											e.team.MemberModels = map[string]viewmodel.TeamMemberModel{}
										}
										e.team.MemberModels[id] = next
										m.changed()
									},
								}
							}).Key("member-model-"+id).Style(style.Width(190), style.Shrink(0))
						}
					}
					row.Render(c, id, r.Name)
					if !e.def {
						ui.Dynamic(func() {
							m.ObserveTeamCatalog()
							mm := e.team.MemberModels[id]
							if _, selected := m.roleChannelModel(mm.Model); selected != nil && hasNonSpeedFeatures(selected.Features) {
								ui.Row().Key("member-features-"+id).Style(style.Padding(0, 16, 12, 56), style.Gap(8), style.Wrap(true)).Children(func() {
									renderModelFeaturePickers(c, &mm.Features, selected, func() { e.team.MemberModels[id] = mm; m.changed() })
								})
							}
						})
					}
				}
			}, func() {
				if e.def {
					return
				}
				kit.MenuButton(c, "team-add-role", func(b ui.Element) {
					kit.GhostLook(c, b.Label(t("team_add_role")), false).Style(style.Height(24), style.PaddingX(6), style.Gap(4), style.Shrink(0)).Children(func() {
						ui.Icon(icons.Plus).Style(style.FontSize(14))
						ui.Text(t("team_add_role")).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
					})
				}, func(menu *kit.Menu) {
					for _, r := range m.Roles {
						if slices.Contains(e.team.Members, r.ID) {
							continue
						}
						if menu.Item(r.Name).Mark(func() { kit.RoleAvatar(c, r.ID, r.Avatar, kit.MenuMark) }).Chosen() {
							defer m.changed()
							e.team.Members = append(e.team.Members, r.ID)
							if e.team.GroupLead == "" {
								e.team.GroupLead = r.ID
								seedGroupLeadModel(e)
							}
						}
					}
				}).Key("add-role")
			})
		})

	}
	secondary := membersForm
	if e.def {
		details := fields
		fields = func() { details(); membersForm() }
		secondary = nil
	}
	kit.CatalogEditor(c, editorOpen(&e.open, e.pending || e.locked, m.changed), title, e.team.Name, mark, fields, secondary, func() {
		kit.DialogFooter(c, func() {
			deleting := e.team.ID != "" && m.teamDeleting == e.team.ID
			busy := e.pending || e.locked || deleting
			if !e.def && e.team.ID != "" {
				kit.Secondary(c, t("team_duplicate")).Key("duplicate").Disabled(busy).OnClick(func() {
					x := cloneTeamView(e.team)
					x.ID, x.DraftID, x.Key, x.Name, x.Revision = "", protocol.NewTeamID().String(), "", t("team_copy_name", "name", x.Name), 0
					e.team = x
					m.changed()
					e.hadGroupLead = false
					e.seededLeadModel = false
				})
				kit.Danger(c, t("team_delete")).Key("delete").Disabled(busy).OnClick(func() { m.teamRemoving = e.team.ID; m.changed() })
			}
			ui.Spacer()
			if e.def {
				kit.Secondary(c, t("close")).Key("close").OnClick(func() { e.open = false; m.changed() })
				return
			}
			kit.Secondary(c, t("settings_cancel")).Key("cancel").Disabled(busy).OnClick(func() { e.open = false; m.changed() })
			action := t("settings_save")
			if e.team.ID == "" {
				action = t("team_create")
			}
			kit.PrimaryBusy(c, action, false, e.pending || deleting).Key("ok").OnClick(func() {
				defer m.changed()
				if e.team.GroupLead == "" {
					if len(e.team.Members) == 1 {
						e.team.GroupLead = e.team.Members[0]
					} else {
						kit.Toast(c, kit.Failed, t("team_group_lead_required"))
						return
					}
				}
				seedGroupLeadModel(e)
				if m.Live && m.TeamActions != nil {
					e.pending = true
					token := new(bool)
					e.request = token
					m.TeamActions.SaveTeam(e.team, func(outcome kit.Outcome) {
						defer m.changed()
						if e.request != token {
							return
						}
						e.pending = false
						e.locked = outcome == kit.Uncertain
						if outcome == kit.Done {
							e.open = false
						}
					})
					return
				}
				if problem := m.saveTeamDraft(e.team, true); problem != "" {
					kit.Toast(c, kit.Failed, t(problem))
					return
				}
				kit.Toast(c, kit.Done, t("team_saved"))
				e.open = false
			})
		})
	})

}

// saveTeam checks and stores a team: the i18n key of the problem, or "".
func (m *page) saveTeam(x viewmodel.Team) string {
	return m.saveTeamDraft(x, false)
}

func (m *page) saveTeamDraft(x viewmodel.Team, allowDuplicateName bool) string {
	x.Name = strings.TrimSpace(x.Name)
	if x.Name == "" {
		return "team_invalid"
	}
	if !allowDuplicateName {
		for _, y := range m.Teams {
			if y.ID != x.ID && strings.EqualFold(y.Name, x.Name) {
				return "team_name_taken"
			}
		}
	}
	if tm := m.team(x.ID); tm != nil {
		*tm = x
		return ""
	}
	x.ID = fmt.Sprintf("team-%d", len(m.Teams)+1)
	m.Teams = append(m.Teams, x)
	return ""
}

// saveRole checks and stores a role: the i18n key of the problem, or "".
func (m *page) saveRole(r viewmodel.Role) string {
	r.Name, r.Key = strings.TrimSpace(r.Name), strings.TrimSpace(r.Key)
	valid := r.Key != "" && r.Name != ""
	for _, ch := range r.Key {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			valid = false
		}
	}
	if !valid {
		return "teams_role_invalid"
	}
	for _, y := range m.Roles {
		if y.ID != r.ID && y.Key == r.Key {
			return "role_duplicate"
		}
	}
	if x := m.role(r.ID); x != nil {
		*x = r
		return ""
	}
	r.ID = r.Key
	m.Roles = append(m.Roles, r)
	return ""
}

// roleDialog pairs identity and model settings with instructions and skills.
func roleDialog(c *ui.Context, m *page) {
	e := &m.roleEdit
	if !e.open {
		m.botSkillInstall.stop()
		m.botSkillInstall.open = false
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("teams_role_edit")
	if e.role.ID == "" {
		title = t("role_new")
	}
	locked := e.pending || e.locked
	avatar, none, shuffle := t("role_avatar"), t("role_avatar_none"), t("role_avatar_shuffle")
	kit.CatalogEditor(c, editorOpen(&e.open, e.pending || e.locked, m.changed), title, e.role.Name, func() {
		kit.BotAvatarPicker(c, "picker", draftSignal(&e.role.Avatar), kit.BotAvatarPickerProps{
			Label: avatar, None: none, Shuffle: shuffle,
			Default: protocol.BotAvatarFor(e.role.ID), Disabled: locked,
		})
	}, func() {
		ui.Row().Key("identity-fields").Style(style.Gap(14), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				kit.Field(c, "name", t("settings_name"), "", func() {
					ui.TextInput(draftSignal(&e.role.Name)).Key("input").Label(t("settings_name")).Placeholder(t("form_name_hint")).Style(style.Width(style.Fill)).Disabled(locked)
				})
			})
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				kit.Field(c, "key", t("role_id"), "", func() {
					ui.TextInput(draftSignal(&e.role.Key)).Key("input").Label(t("role_id")).Placeholder(t("teams_key_hint")).Style(style.Width(style.Fill)).Disabled(locked)
				})
			})
		})
		kit.Field(c, "description", t("teams_description"), t("role_description_hint"), func() {
			ui.TextInput(draftSignal(&e.role.Description)).Key("input").Label(t("teams_description")).Placeholder(t("role_description_placeholder")).Style(style.Width(style.Fill)).Disabled(locked)
		})
		ui.Column().Key("model-wrap").Disabled(locked).Children(func() {
			modelField(c, m, "model", t("teams_model"), "role_inherit", &e.role.Model, &e.role.Effort, &e.role.Features)
		})
		kit.Field(c, "instructions", t("role_instructions"), "", func() {
			ui.TextArea(draftSignal(&e.role.Instructions)).Key("input").Label(t("role_instructions")).Style(style.Width(style.Fill), style.MinHeight(192)).Disabled(locked)
		})
	}, func() {
		if e.role.ID == "" {
			p := theme.Of(c)
			ui.Row().Key("market-banner").Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(12), style.Align(style.Center), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Surface)).Children(func() {
				ui.Icon(icons.Bot).Style(style.FontSize(18), style.TextColor(p.MutedForeground))
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
					ui.Text(t("role_browse_market")).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
					ui.Text(t("role_browse_market_hint")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.Width(style.Fill))
				})
				kit.Secondary(c, t("role_browse_market")).Key("open-market").Disabled(locked).OnClick(func() {
					e.open = false
					m.changed()
					if m.TeamActions != nil && m.TeamActions.OpenMarketBots != nil {
						m.TeamActions.OpenMarketBots()
						return
					}
					kit.PreviewNotice(c)
				})
			})
		}
		if e.role.ID != "" || len(e.role.BotSkills) > 0 {
			p := theme.Of(c)
			// Sync live BotSkills from projected role when open.
			if liveRole := m.role(e.role.ID); liveRole != nil && liveRole.Revision >= e.role.Revision {
				e.role.BotSkills = liveRole.BotSkills
			}
			ui.Column().Key("bot-skills").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Row().Key("head").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					ui.Text(t("role_bot_skills_title")).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
					ui.Spacer()
					if e.role.ID != "" && !locked {
						kit.Action(c, icons.Plus, t("bot_skill_add"), false).Key("add-skill").OnClick(func() {
							m.botSkillInstall.stop()
							m.botSkillInstall.open = true
							m.changed()
							m.botSkillInstall.tab = 0
							m.botSkillInstall.query = ""
							m.botSkillInstall.loaded = false
							m.botSkillInstall.failed = false
							m.botSkillInstall.results = nil
							m.botSkillInstall.pending = nil
							if len(m.SkillList) == 0 {
								m.botSkillInstall.tab = 1
							}
						})
					}
				})
				if len(e.role.BotSkills) == 0 {
					kit.EmptyBox(c, "empty", t("bot_skill_empty"))
				} else {
					ui.Column().Key("rows").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
						for _, sk := range e.role.BotSkills {
							skill := sk
							isPreinstalled := skill.Origin == "" || skill.Origin == string(protocol.RoleSkillOriginPreinstalled)
							ui.Row().Key(skill.ID).Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10), style.Align(style.Center), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Surface)).Children(func() {
								ui.Icon(icons.BookOpen).Style(style.FontSize(14), style.TextColor(p.MutedForeground), style.Shrink(0))
								ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
									ui.Row().Key("title").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
										ui.Text(skill.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"))
										if isPreinstalled {
											kit.Badge(c, t("bot_skill_preinstalled"), kit.Neutral).Style(style.Shrink(0))
										}
									})
									if skill.Description != "" {
										ui.Text(skill.Description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.Width(style.Fill), style.MaxLines(2), style.Ellipsis("…"))
									}
								})
								enabled := skill.Enabled
								if m.Live && m.TeamActions != nil && m.TeamActions.ToggleRoleSkill != nil {
									ui.Switch(draftSignal(&enabled, func() {
										m.TeamActions.ToggleRoleSkill(e.role, skill.ID, enabled, m.skillResult(nil))
									}), "").Key("toggle").Label(skill.Name).Disabled(locked)
								}
								if !isPreinstalled && !locked && m.Live && m.TeamActions != nil && m.TeamActions.RemoveRoleSkill != nil {
									kit.Action(c, icons.Trash, t("bot_skill_remove"), false).Key("remove").OnClick(func() {
										m.TeamActions.RemoveRoleSkill(e.role, skill.ID, m.skillResult(nil))
									})
								}
							})
						}
					})
				}
			})
		}

	}, func() {
		teamFooter(c, t("role_save"), e.pending, e.locked, func() { e.open = false; m.changed() }, func() {
			m.submitRole(c)
		})
	})

	botSkillInstallDialog(c, m)
}

func syncBotSkillSources(m *page) {
	st := &m.botSkillInstall
	if st.sourcesLoaded || !m.Live || m.PackageActions == nil || m.PackageActions.Catalog == nil {
		return
	}
	if len(m.MarketSources[protocol.MarketKindSkills]) > 0 {
		st.sourcesLoaded = true
		return
	}
	catNode := m.PackageActions.Catalog.Node()
	if catNode == nil || catNode.ListMarketSources == nil {
		return
	}
	st.sourcesLoaded = true
	enqueue := m.PackageActions.Catalog.Enqueue
	if !catNode.Run(func() {
		listed, err := catNode.ListMarketSources(catNode.Context)
		enqueue(func(*ui.Context) {
			defer m.changed()
			if err != nil || m.PackageActions == nil || m.PackageActions.Catalog == nil || m.PackageActions.Catalog.Node() != catNode {
				return
			}
			grouped := make(map[protocol.MarketKind][]protocol.MarketSourceDescriptor, 4)
			for _, src := range listed.Sources {
				grouped[src.Kind] = append(grouped[src.Kind], src)
			}
			if m.MarketSources == nil {
				m.MarketSources = grouped
			} else {
				for k, v := range grouped {
					m.MarketSources[k] = v
				}
			}
		})
	}) {
		st.sourcesLoaded = false
	}
}

func syncBotSkillMarket(c *ui.Context, m *page, activeSource string, force bool) {
	st := &m.botSkillInstall
	if !m.Live || m.PackageActions == nil || m.PackageActions.Catalog == nil {
		return
	}
	catNode := m.PackageActions.Catalog.Node()
	if catNode == nil || catNode.SearchSkills == nil {
		return
	}
	trimmedQuery := strings.TrimSpace(st.query)
	clearedQuery := st.loaded && st.loadedQuery != "" && trimmedQuery == ""
	if !force && st.loaded && st.loadedSource == activeSource && !clearedQuery {
		return
	}
	if st.loadedSource != activeSource || st.loadedQuery != trimmedQuery {
		st.results = nil
	}
	st.stop()
	ctx, cancel := context.WithCancel(catNode.Context)
	st.cancel = cancel
	st.loading = true
	st.failed = false
	st.loaded = true
	st.loadedSource = activeSource
	st.loadedQuery = trimmedQuery
	query := st.loadedQuery
	legacy := settings.SkillLegacySource(activeSource)
	enqueue := m.PackageActions.Catalog.Enqueue
	if !catNode.Run(func() {
		page, err := catNode.SearchSkills(ctx, protocol.CommandSearchSkillCatalogPayload{
			Source:   legacy,
			SourceID: activeSource,
			Query:    query,
			Page:     1,
			Force:    force,
		})
		if err == nil {
			page.Entries = slices.DeleteFunc(slices.Clone(page.Entries), func(entry protocol.PluginSkillcatalogEntry) bool {
				return settings.IsPluginOwnedMarketSkill(entry, plugins.OfficialRepository)
			})
		}
		enqueue(func(*ui.Context) {
			defer m.changed()
			if ctx.Err() != nil || st.cancel == nil {
				cancel()
				return
			}
			cancel()
			st.cancel = nil
			st.loading = false
			if err != nil || page.Unavailable {
				st.failed = true
				return
			}
			if catNode.RememberSkills != nil {
				catNode.RememberSkills(page.Entries)
			}
			locale := ""
			if catNode.Locale != nil {
				locale = i18n.Match(catNode.Locale())
			}
			rows := make([]viewmodel.Skill, 0, len(page.Entries))
			for _, entry := range page.Entries {
				row := viewmodel.Skill{ID: entry.ID, Name: entry.Name, Origin: entry.Origin}
				if entry.Description != nil {
					row.Description = *entry.Description
				}
				if entry.DisplayName != nil {
					row.Name = *entry.DisplayName
				}
				if title := entry.DisplayLocales[locale]; title != "" {
					row.Name = title
				}
				if text := entry.DescriptionLocales[locale]; text != "" {
					row.Description = text
				}
				rows = append(rows, row)
			}
			st.results = rows
		})
	}) {
		st.stop()
	}
}

func botSkillInstallDialog(c *ui.Context, m *page) {
	st := &m.botSkillInstall
	if !st.open || m.roleEdit.role.ID == "" {
		st.stop()
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	p := theme.Of(c)
	e := &m.roleEdit
	existing := e.role.BotSkills
	if liveRole := m.role(e.role.ID); liveRole != nil && liveRole.Revision >= e.role.Revision {
		existing = liveRole.BotSkills
	}
	hasSkill := func(id, name string) bool {
		return slices.ContainsFunc(existing, func(sk viewmodel.RoleSkillSummary) bool {
			return strings.EqualFold(sk.ID, id) || strings.EqualFold(sk.Name, name)
		})
	}
	if st.pending == nil {
		st.pending = map[string]bool{}
	}
	syncBotSkillSources(m)
	sources := m.SourcesForKind(protocol.MarketKindSkills)
	activeSource := st.sourceID
	if activeSource == "" || !slices.ContainsFunc(sources, func(s protocol.MarketSourceDescriptor) bool { return s.ID == activeSource }) {
		activeSource = m.ActiveSourceID(protocol.MarketKindSkills, c.Locale())
	}
	if st.tab == 1 {
		syncBotSkillMarket(c, m, activeSource, false)
	}
	title := t("bot_skill_install_title")
	content := func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(12)).Children(func() {
			query := draftSignal(&st.query)
			ui.Row().Key("controls").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				kit.Segmented(c, "tab", draftSignal(&st.tab, m.changed), []string{t("bot_skill_tab_global"), t("bot_skill_tab_market")}, kit.SegmentedProps{}).Style(style.Shrink(0))
				ui.Spacer()
				ui.SearchField(query).OnSubmit(func() {
					if st.tab == 1 {
						syncBotSkillMarket(c, m, activeSource, true)
						m.changed()
					}
				}).Key("query").Placeholder(t("search")).Label(t("search")).Style(style.Width(160))
				if st.tab == 1 && len(sources) > 1 {
					locale := c.Locale()
					activeLabel := activeSource
					for _, src := range sources {
						if src.ID == activeSource {
							activeLabel = protocol.LocalizedMarketSourceLabel(src, locale)
							break
						}
					}
					kit.MenuButton(c, "bot-skill-source", func(b ui.Element) {
						kit.Subtle(c, b, kit.SubtleProps{Text: activeLabel, Color: p.Foreground})
					}, func(menu *kit.Menu) {
						for _, src := range sources {
							s := src
							lbl := protocol.LocalizedMarketSourceLabel(s, locale)
							if menu.Item(lbl).Checked(s.ID == activeSource).Chosen() {
								st.sourceID = s.ID
								m.changed()
								st.loaded = false
								syncBotSkillMarket(c, m, s.ID, false)
							}
						}
					}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd, CheckRight: true}).Key("source")
				}
			})
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				isGlobal := st.tab == 0
				if !isGlobal && st.loading && len(st.results) == 0 {
					ui.Row().Key("loading").Style(style.Width(style.Fill), style.Height(140), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
						kit.BusyAction(c, t("loading")).Key("spin")
						ui.Text(t("loading")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					})
					return
				}
				if !isGlobal && st.failed && len(st.results) == 0 {
					kit.Result(c, kit.ResultProps{
						Icon:  icons.BookOpen,
						Title: t("unavailable"),
						Card:  true,
						Extra: func() {
							kit.Secondary(c, t("settings_retry")).Key("retry").OnClick(func() {
								syncBotSkillMarket(c, m, activeSource, true)
							})
						},
					})
					return
				}
				var list []viewmodel.Skill
				if isGlobal {
					list = m.SkillList
				} else if m.Live {
					list = st.results
				} else {
					list = m.MarketSkills
				}
				var filtered []viewmodel.Skill
				for _, sk := range list {
					if isGlobal && q != "" && !strings.Contains(strings.ToLower(sk.Name+" "+sk.Description), q) {
						continue
					}
					filtered = append(filtered, sk)
				}
				if len(filtered) == 0 {
					kit.Result(c, kit.ResultProps{Icon: icons.BookOpen, Title: t("bot_skill_empty"), Card: true})
				} else {
					ui.ScrollView().Key("scroll").Style(style.Width(style.Fill), style.MaxHeight(340)).Children(func() {
						ui.Column().Key("items").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
							for _, sk := range filtered {
								item := sk
								installed := hasSkill(item.ID, item.Name)
								busy := st.pending[item.ID]
								ui.Row().Key(item.ID).Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10), style.Align(style.Center), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Surface)).Children(func() {
									ui.Icon(icons.BookOpen).Style(style.FontSize(14), style.TextColor(p.MutedForeground), style.Shrink(0))
									ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Text(item.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"))
										if item.Description != "" {
											ui.Text(item.Description).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.Ellipsis("…"))
										}
									})
									switch {
									case busy:
										kit.BusyAction(c, t("market_install")).Key("busy")
									case installed:
										kit.Action(c, icons.CircleCheck, t("market_installed"), true).Key("done").Style(style.TextColor(p.Success))
									default:
										kit.Action(c, icons.Download, t("market_install"), false).Key("install").OnClick(func() {
											if !m.Live || m.TeamActions == nil {
												kit.PreviewNotice(c)
												return
											}
											pending := st.pending
											if pending[item.ID] {
												return
											}
											pending[item.ID] = true
											m.changed()
											done := m.skillResult(func() { delete(pending, item.ID) })
											if isGlobal && m.TeamActions.InstallRoleSkillFromGlobal != nil {
												m.TeamActions.InstallRoleSkillFromGlobal(e.role, item.ID, done)
											} else if !isGlobal && m.TeamActions.InstallRoleSkillFromMarket != nil {
												m.TeamActions.InstallRoleSkillFromMarket(e.role, item.ID, done)
											} else {
												done(kit.Failed, viewmodel.Role{})
											}
										})
									}
								})
							}
						})
					})
				}
			})
		})
	}
	kit.Dialog(c, draftSignal(&st.open, func() { st.stop(); m.changed() }), func(panel ui.Element) {
		panel.Key("bot-skill-install").Style(style.Width(func() float32 { return settings.DialogWidth(c, 560) })).Label(title)
		ui.Dynamic(content)
	})
}

func (m *page) submitRole(c *ui.Context) {
	defer m.changed()
	e := &m.roleEdit
	if e.pending {
		return
	}
	e.role.ReadOnly = false
	if m.Live && m.TeamActions != nil {
		e.pending = true
		token := new(bool)
		e.request = token
		m.TeamActions.SaveRole(e.role, func(outcome kit.Outcome) {
			defer m.changed()
			if e.request != token {
				return
			}
			e.pending = false
			e.locked = outcome == kit.Uncertain
			if outcome == kit.Done {
				e.open = false
			}
		})
		return
	}
	if problem := m.saveRole(e.role); problem != "" {
		kit.Toast(c, kit.Failed, i18n.T(c, problem))
		return
	}
	kit.Toast(c, kit.Done, i18n.T(c, "teams_role_saved"))
	e.open = false
}

// teamFooter keeps uncertain drafts available for an explicit retry.
func teamFooter(c *ui.Context, action string, pending, locked bool, cancel, save func()) {
	kit.DialogFooter(c, func() {
		kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").Disabled(pending || locked).OnClick(cancel)
		kit.PrimaryBusy(c, action, false, pending).Key("ok").OnClick(save)
	})
}

func editorOpen(field *bool, locked bool, refresh func()) *ui.Signal[bool] {
	open := ui.NewSignal(*field)
	ui.Watch(open.Get, func(next, _ bool) {
		if !next {
			if locked {
				open.Set(true)
				return
			}
			*field = false
			refresh()
		}
	})
	return open
}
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
