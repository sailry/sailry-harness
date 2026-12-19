//go:build !mygo1

package desktop

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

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
			ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
				settings.HeadingCount(c, i18n.T(c, "teams_roles"), len(s.Roles))
				settings.HeadingCount(c, i18n.T(c, "teams_groups"), len(s.Teams))
			})
		},
		Render: func(c *ui.Context, s *settings.State) { pageFor(s.Model).render(c, s.Floating == nil) },
		Dialogs: func(c *ui.Context, model *settings.Model) bool {
			m := pageFor(model)
			m.dialogs(c)
			return m.teamEdit.open || m.roleEdit.open || m.teamRemoving != "" || m.roleRemoving != "" || m.teamDeleting != "" || m.roleDeleting != ""
		},
	}
}

type page struct {
	*settings.Model
	*pageState
}

type pageState struct {
	tab   int
	grid  [2]bool
	query [2]string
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
		state = &pageState{editors: &editors{}, grid: [2]bool{true, true}}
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

func (m *page) render(c *ui.Context, showDialogs bool) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	botsEmpty := len(m.Roles) == 0
	groupsEmpty := len(m.Teams) == 0
	ui.Column(c.Key("teams")).Gap(16).Children(func() {
		ui.Row(c.Key("bar")).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			kit.Segmented(c, "tabs", &m.tab, []string{t("teams_roles"), t("teams_groups")}, kit.SegmentedProps{}).Label(t("settings_teams"))
			ui.Spacer(c)
			if m.tab == tabBots && !botsEmpty || m.tab == tabGroups && !groupsEmpty {
				ui.SearchField(c.Key(m.tab), &m.query[m.tab]).Placeholder(t("settings_search")).Label(t("settings_search")).Width(186)
				kit.CatalogView(c, &m.grid[m.tab])
			}
			if m.tab == tabBots {
				if botsEmpty {
					return
				}
				ui.Row(c.Key("bot-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
					kit.Secondary(c.Key("market-bots"), t("role_browse_market")).OnClick(func() {
						if m.TeamActions != nil && m.TeamActions.OpenMarketBots != nil {
							m.TeamActions.OpenMarketBots()
							return
						}
						kit.PreviewNotice(c)
					})
					settings.IconButton(c, "new", icons.Plus, t("role_new"), true, false).OnClick(func() {
						m.roleEdit = roleEditor{open: true}
					})
				})
				return
			}
			if groupsEmpty {
				return
			}
			settings.IconButton(c, "new", icons.Plus, t("team_new"), true, false).OnClick(func() {
				m.teamEdit = teamEditor{open: true, team: viewmodel.Team{DraftID: protocol.NewTeamID().String()}}
			})
		})
		if m.tab == tabBots {
			if botsEmpty {
				kit.Result(c, kit.ResultProps{Icon: icons.Bot, Title: t("teams_roles_empty"), Card: true, Extra: func() {
					ui.Row(c.Key("empty-bot-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
						kit.PrimaryBusy(c.Key("market-bots"), t("role_browse_market"), false, false).OnClick(func() {
							if m.TeamActions != nil && m.TeamActions.OpenMarketBots != nil {
								m.TeamActions.OpenMarketBots()
								return
							}
							kit.PreviewNotice(c)
						})
						kit.Secondary(c.Key("new-bot"), t("role_new")).OnClick(func() { m.roleEdit = roleEditor{open: true} })
					})
				}})
			} else {
				roleRows(c, m)
			}
		} else if groupsEmpty {
			kit.Result(c, kit.ResultProps{Icon: icons.Users, Title: t("teams_groups_empty"), Card: true, Extra: func() {
				kit.PrimaryBusy(c.Key("new-group"), t("team_new"), false, false).OnClick(func() {
					m.teamEdit = teamEditor{open: true, team: viewmodel.Team{DraftID: protocol.NewTeamID().String()}}
				})
			}})
		} else {
			teamRows(c, m)
		}
	})
	if showDialogs {
		m.dialogs(c)
	}
}

// dialogs are the page's open editors and delete confirmations. The page
// draws them over its list; opened from elsewhere (openRosterEditor), they
// float over the window's current page alone.
func (m *page) dialogs(c *ui.Context) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	teamDialog(c, m)
	roleDialog(c, m)
	drafts := m.editors
	if tm := m.team(drafts.teamRemoving); tm != nil {
		open := true
		if settings.Confirm(c, "delete-team", &open, t("team_delete"), t("team_delete_prompt", "name", tm.Name), t("settings_delete")) {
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
		if !open {
			drafts.teamRemoving = ""
		}
	}
	if r := m.role(drafts.roleRemoving); r != nil {
		open := true
		if settings.Confirm(c, "delete-role", &open, t("settings_delete"), t("teams_role_delete_prompt", "name", r.Name), t("settings_delete")) {
			if m.Live && m.TeamActions != nil {
				id := r.ID
				if drafts.roleDeleting != id {
					drafts.roleDeleting = id
					if drafts.roleEdit.open && drafts.roleEdit.role.ID == id {
						drafts.roleEdit.pending = true
					}
					m.TeamActions.RemoveRole(*r, func(outcome kit.Outcome) {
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
		if !open {
			drafts.roleRemoving = ""
		}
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

func (m *page) roster(c *ui.Context, rows func()) {
	el := ui.Column(c.Key("roster")).FillWidth()
	el.Children(func() {
		if m.grid[m.tab] {
			kit.CatalogGrid(c, kit.CatalogWidth(c, el), rows)
		} else {
			kit.Card(c, rows)
		}
	})
}

func (m *page) rosterItem(c *ui.Context, id, name, desc string, tags []string, avatar func(float32), details func(), open, actions func()) {
	p := theme.Of(c)
	if !m.grid[m.tab] {
		kit.Entry(c, id, func() {
			row := kit.MediaRecord(c, name, func() { avatar(kit.TileSize) }, func() { kit.Tags(c, tags...) }, details)
			if open != nil {
				row.Cursor(ui.CursorPointer).OnClick(open)
			}
		}, nil, actions)
		return
	}
	card := kit.SettingsCard(c, ui.Column(c.Key(id)).Padding(18).Gap(12))
	card.Children(func() {
		if open != nil {
			ui.ButtonBase(c.Key("edit")).Label(name).Absolute().Left(0).Top(0).Right(0).Bottom(0).Cursor(ui.CursorPointer).OnClick(open)
		}
		ui.Row(c).PassThrough().ZIndex(1).AlignItems(ui.Start).FillWidth().Children(func() {
			ui.Row(c).IgnoreInput(true).Children(func() { avatar(56) })
			ui.Spacer(c)
			actions()
		})
		ui.Column(c).IgnoreInput(true).Gap(5).MinWidth(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, name).FontSize(17).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
				ui.Row(c).MaxWidthPercent(53).ClipX().Children(func() { kit.Tags(c, tags...) })
			})
			ui.Text(c, desc).Height(22).FontSize(kit.RowFont).SingleLine().Ellipsis("…").TextColor(p.MutedForeground)
		})
		ui.Box(c).FillWidth().Height(1).Background(p.Separator())
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).IgnoreInput(true).Children(details)
	})
}

// teamRows lists saved groups with member portraits and a unified vertical menu.
func teamRows(c *ui.Context, m *page) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	var shown []int
	for i, tm := range m.Teams {
		if m.matches(tm.Name, tm.Description, tm.Key) {
			shown = append(shown, i)
		}
	}
	if len(shown) == 0 {
		kit.Result(c, kit.ResultProps{Icon: icons.Users, Title: t("directory_no_matches")})
		return
	}
	m.roster(c, func() {
		for _, i := range shown {
			tm := m.Teams[i]
			busy := m.teamDeleting == tm.ID
			var faces []string
			for _, id := range tm.Members {
				if r := m.role(id); r != nil {
					faces = append(faces, kit.MemberAvatar(r.ID, r.Avatar))
				}
			}
			desc := tm.Description
			if desc == "" {
				desc = roleCount(c, len(tm.Members))
			}
			var tags []string
			if tm.ConfigurationReadOnly {
				tags = append(tags, t("configuration_follow_from_source"))
			}
			open := func() {
				if tm.ConfigurationReadOnly || busy {
					return
				}
				x := cloneTeamView(tm)
				m.teamEdit = teamEditor{open: true, hadGroupLead: x.GroupLead != "", team: x}
			}
			var edit func()
			if !tm.ConfigurationReadOnly && !busy {
				edit = open
			}
			summary := desc
			if m.grid[m.tab] {
				summary = roleCount(c, len(tm.Members))
				if tm.Description == "" {
					var names []string
					for _, id := range tm.Members {
						if r := m.role(id); r != nil {
							names = append(names, r.Name)
						}
					}
					desc = strings.Join(names, ", ")
				}
			}
			m.rosterItem(c, tm.ID, tm.Name, desc, tags, func(size float32) { kit.SquadAvatar(c, tm.ID, faces, size) }, func() {
				if m.grid[m.tab] {
					ui.Icon(c, icons.Users).FontSize(16).TextColor(theme.Of(c).MutedForeground)
				}
				ui.Text(c, summary).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			}, edit, func() {
				if busy {
					kit.BusyAction(c.Key("busy"), tm.Name)
					return
				}
				kit.MenuButton(c.Key("menu"), "team-menu-"+tm.ID, func(b ui.Element) {
					kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
				}, func(menu *kit.Menu) {
					if menu.Item(t("settings_edit")).Icon(icons.Pencil).Disabled(tm.ConfigurationReadOnly).Chosen() {
						open()
					}
					if menu.Item(t("team_duplicate")).Icon(icons.Copy).Disabled(tm.ConfigurationReadOnly).Chosen() {
						x := cloneTeamView(tm)
						x.ID, x.DraftID, x.Key, x.Name, x.Revision = "", protocol.NewTeamID().String(), "", t("team_copy_name", "name", x.Name), 0
						m.teamEdit = teamEditor{open: true, team: x}
					}
					menu.Separator()
					if menu.Item(t("team_delete")).Icon(icons.Trash).Danger().Disabled(tm.ConfigurationReadOnly).Chosen() {
						m.teamRemoving = tm.ID
					}
				}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
			})
		}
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
	p := theme.Of(c)
	var shown []int
	for i, r := range m.Roles {
		channel, model, _ := m.roleModelDetails(c, r)
		if m.matches(r.Name, r.Description, r.Key, channel, model) {
			shown = append(shown, i)
		}
	}
	if len(shown) == 0 {
		kit.Result(c, kit.ResultProps{Icon: icons.Bot, Title: t("directory_no_matches")})
		return
	}
	m.roster(c, func() {
		for _, i := range shown {
			r := m.Roles[i]
			busy := m.roleDeleting == r.ID
			channel, model, effort := m.roleModelDetails(c, r)
			tags := []string{channel}
			if len(r.BotSkills) > 0 && !m.grid[m.tab] {
				tags = append(tags, t("market_bot_skills_count", "count", len(r.BotSkills)))
			}
			if r.ConfigurationReadOnly {
				tags = append(tags, t("configuration_follow_from_source"))
			}
			open := func() {
				if r.ConfigurationReadOnly || busy {
					return
				}
				m.roleEdit = roleEditor{open: true, role: r}
			}
			var edit func()
			if !r.ConfigurationReadOnly && !busy {
				edit = open
			}
			desc := r.Description
			if desc == "" {
				desc = r.Key
			}
			m.rosterItem(c, r.ID, r.Name, desc, tags, func(size float32) { kit.RoleAvatar(c, r.ID, r.Avatar, size) }, func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					if m.grid[m.tab] {
						ui.Icon(c, icons.Cpu).FontSize(16).TextColor(p.MutedForeground)
					}
					ui.Text(c, model).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
					if effort != "" {
						ui.Text(c, effort).FontSize(kit.RowFont).TextColor(p.SecondaryInk()).SingleLine().Ellipsis("…").MaxWidthPercent(32)
					}
					if m.grid[m.tab] && len(r.BotSkills) > 0 {
						kit.Badge(c, t("market_bot_skills_count", "count", len(r.BotSkills)), kit.Neutral)
					}
				})
			}, edit, func() {
				if busy {
					kit.BusyAction(c.Key("busy"), r.Name)
					return
				}
				kit.MenuButton(c.Key("menu"), "role-menu-"+r.ID, func(b ui.Element) {
					kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
				}, func(menu *kit.Menu) {
					if menu.Item(t("settings_edit")).Icon(icons.Pencil).Disabled(r.ConfigurationReadOnly).Chosen() {
						open()
					}
					menu.Separator()
					if menu.Item(t("settings_delete")).Icon(icons.Trash).Danger().Disabled(r.ConfigurationReadOnly).Chosen() {
						m.roleRemoving = r.ID
					}
				}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
			})
		}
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
		ui.Row(c).Gap(8).Wrap().Children(func() {
			kit.ModelSelect(c.Key("model"), kit.ModelSelectProps{Label: label, None: i18n.T(c, follow), Models: m.TeamModelOptions,
				Model: *model, Effort: *effort, AutoEffort: i18n.T(c, "role_effort_inherit"),
				Speed: featureSpeed(*features), AutoSpeed: i18n.T(c, "role_effort_inherit"),
				Hooks: m.ModelPickerHooks, Placement: "settings",
				OnSpeedChange: func(speed string) {
					setFeatureSpeed(features, speed)
				},
				OnChange: func(id, level string) {
					if id != *model {
						level, *features = "", nil
					}
					*model, *effort = id, level
				}}).Grow(1)
			_, selected := m.roleChannelModel(*model)
			if selected == nil || !hasNonSpeedFeatures(selected.Features) {
				return
			}
			renderModelFeaturePickers(c, features, selected)
		})
	})
}

func renderModelFeaturePickers(c *ui.Context, features *map[string]string, selected *viewmodel.ChannelModel) {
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
		if settings.Pick(c, "feature-"+f.ID, f.Name, &at, shown, false).Width(140).Changed() {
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
		}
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
		ui.Column(c.Key("fields")).FillWidth().Gap(16).Disabled(e.pending || e.locked).Children(func() {
			if e.def {
				ui.Text(c, t("team_default_description")).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground)
			} else {
				kit.Field(c, "name", t("settings_name"), "", func() {
					ui.TextInput(c.Key("input"), &e.team.Name).Label(t("settings_name")).Placeholder(t("form_name_hint")).FillWidth()
				})
				kit.Field(c, "description", t("teams_description"), "", func() {
					ui.TextInput(c.Key("input"), &e.team.Description).Label(t("teams_description")).Placeholder(t("teams_description")).FillWidth()
				})
				kit.Field(c, "instructions", t("team_lead_instructions"), t("team_instructions_hint"), func() {
					ui.TextArea(c.Key("input"), &e.team.Instructions).Label(t("team_lead_instructions")).FillWidth().MinHeight(80)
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
					kit.MenuButton(c.Key("coordinator-pick"), menuID, func(b ui.Element) {
						p := theme.Of(c)
						disabled := len(candidateRoles) == 0
						open := kit.MenuOpen(c, menuID)
						b.Label(t("team_group_lead")).FillWidth().Height(32).PaddingX(10).Gap(8).Radius(p.Radius).
							Border(1, p.Input).Background(p.Surface).AlignItems(ui.Center).Disabled(disabled)
						if !disabled && (open || b.Hovered() || b.Pressed()) {
							b.Background(p.Hover)
						}
						chevron := icons.ChevronDown
						if open {
							chevron = icons.ChevronUp
						}
						b.Children(func() {
							if leadRole != nil {
								kit.RoleAvatar(c, leadRole.ID, leadRole.Avatar, 20)
								ui.Text(c, leadRole.Name).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							} else {
								ui.Text(c, t("team_group_lead_none")).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							}
							ui.Icon(c, chevron).FontSize(14).Shrink(0).TextColor(p.MutedForeground)
						})
					}, func(menu *kit.Menu) {
						if menu.Item(t("team_group_lead_none")).Checked(e.team.GroupLead == "").Chosen() {
							e.team.GroupLead = ""
						}
						if len(candidateRoles) > 0 {
							menu.Separator()
						}
						for _, role := range candidateRoles {
							r := role
							if menu.Item(r.Name).Mark(func() { kit.RoleAvatar(c, r.ID, r.Avatar, kit.MenuMark) }).Checked(e.team.GroupLead == r.ID).Chosen() {
								e.team.GroupLead = r.ID
								if !slices.Contains(e.team.Members, r.ID) {
									e.team.Members = append(e.team.Members, r.ID)
								}
								seedGroupLeadModel(e)
							}
						}
					}, kit.MenuOptions{MaxHeight: 320, Match: true})
				})
			}

		})
	}
	membersForm := func() {
		ui.Column(c.Key("members-form")).FillWidth().Gap(16).Disabled(e.pending || e.locked).Children(func() {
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
						row.Remove, row.RemoveLabel = func() { removeSquadMember(&e.team, i) }, t("team_member_remove")
						mm := e.team.MemberModels[id]
						row.Trailing = func() {
							kit.ModelSelect(c.Key("member-model-"+id), kit.ModelSelectProps{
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
								},
								OnChange: func(modelID, level string) {
									next := e.team.MemberModels[id]
									if modelID == "" {
										if len(e.team.MemberModels) > 0 {
											delete(e.team.MemberModels, id)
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
								},
							}).Width(190).Shrink(0)
						}
					}
					row.Render(c, id, r.Name)
					if !e.def {
						if mm := e.team.MemberModels[id]; mm.Model != "" {
							if _, selected := m.roleChannelModel(mm.Model); selected != nil && hasNonSpeedFeatures(selected.Features) {
								ui.Row(c.Key("member-features-"+id)).Padding(0, 16, 12, 56).Gap(8).Wrap().Children(func() {
									renderModelFeaturePickers(c, &mm.Features, selected)
								})
								e.team.MemberModels[id] = mm
							}
						}
					}
				}
			}, func() {
				if e.def {
					return
				}
				kit.MenuButton(c.Key("add-role"), "team-add-role", func(b ui.Element) {
					kit.GhostLook(c, b.Label(t("team_add_role")), false).Height(24).PaddingX(6).Gap(4).Shrink(0).Children(func() {
						ui.Icon(c, icons.Plus).FontSize(14)
						ui.Text(c, t("team_add_role")).FontSize(c.Theme().FontSize).SingleLine()
					})
				}, func(menu *kit.Menu) {
					for _, r := range m.Roles {
						if slices.Contains(e.team.Members, r.ID) {
							continue
						}
						if menu.Item(r.Name).Mark(func() { kit.RoleAvatar(c, r.ID, r.Avatar, kit.MenuMark) }).Chosen() {
							e.team.Members = append(e.team.Members, r.ID)
							if e.team.GroupLead == "" {
								e.team.GroupLead = r.ID
								seedGroupLeadModel(e)
							}
						}
					}
				})
			})
		})

	}
	secondary := membersForm
	if e.def {
		details := fields
		fields = func() { details(); membersForm() }
		secondary = nil
	}
	kit.CatalogEditor(c.Key("team-editor"), &e.open, title, e.team.Name, mark, fields, secondary, func() {
		kit.DialogFooter(c, func() {
			deleting := e.team.ID != "" && m.teamDeleting == e.team.ID
			busy := e.pending || e.locked || deleting
			if !e.def && e.team.ID != "" {
				kit.Secondary(c.Key("duplicate"), t("team_duplicate")).Disabled(busy).OnClick(func() {
					x := cloneTeamView(e.team)
					x.ID, x.DraftID, x.Key, x.Name, x.Revision = "", protocol.NewTeamID().String(), "", t("team_copy_name", "name", x.Name), 0
					e.team = x
					e.hadGroupLead = false
					e.seededLeadModel = false
				})
				kit.Danger(c.Key("delete"), t("team_delete")).Disabled(busy).OnClick(func() { m.teamRemoving = e.team.ID })
			}
			ui.Spacer(c)
			if e.def {
				kit.Secondary(c.Key("close"), t("close")).OnClick(func() { e.open = false })
				return
			}
			kit.Secondary(c.Key("cancel"), t("settings_cancel")).Disabled(busy).OnClick(func() { e.open = false })
			action := t("settings_save")
			if e.team.ID == "" {
				action = t("team_create")
			}
			kit.PrimaryBusy(c.Key("ok"), action, false, e.pending || deleting).OnClick(func() {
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
	if !e.open && (e.pending || e.locked) {
		e.open = true
	}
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
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("teams_role_edit")
	if e.role.ID == "" {
		title = t("role_new")
	}
	locked := e.pending || e.locked
	kit.CatalogEditor(c.Key("role-editor"), &e.open, title, e.role.Name, func() {
		kit.BotAvatarPicker(c, "picker", &e.role.Avatar, kit.BotAvatarPickerProps{
			Label: t("role_avatar"), None: t("role_avatar_none"), Shuffle: t("role_avatar_shuffle"),
			Default: protocol.BotAvatarFor(e.role.ID), Disabled: locked,
		})
	}, func() {
		ui.Row(c.Key("identity-fields")).Gap(14).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				kit.Field(c, "name", t("settings_name"), "", func() {
					ui.TextInput(c.Key("input"), &e.role.Name).Label(t("settings_name")).Placeholder(t("form_name_hint")).FillWidth().Disabled(locked)
				})
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				kit.Field(c, "key", t("role_id"), "", func() {
					ui.TextInput(c.Key("input"), &e.role.Key).Label(t("role_id")).Placeholder(t("teams_key_hint")).FillWidth().Disabled(locked)
				})
			})
		})
		kit.Field(c, "description", t("teams_description"), t("role_description_hint"), func() {
			ui.TextInput(c.Key("input"), &e.role.Description).Label(t("teams_description")).Placeholder(t("role_description_placeholder")).FillWidth().Disabled(locked)
		})
		ui.Column(c.Key("model-wrap")).Disabled(locked).Children(func() {
			modelField(c, m, "model", t("teams_model"), "role_inherit", &e.role.Model, &e.role.Effort, &e.role.Features)
		})
		kit.Field(c, "instructions", t("role_instructions"), "", func() {
			ui.TextArea(c.Key("input"), &e.role.Instructions).Label(t("role_instructions")).FillWidth().MinHeight(192).Disabled(locked)
		})
	}, func() {
		if e.role.ID == "" {
			p := theme.Of(c)
			ui.Row(c.Key("market-banner")).FillWidth().Padding(12, 14).Gap(12).AlignItems(ui.Center).Radius(p.Radius).Border(1, p.Border).Background(p.Surface).Children(func() {
				ui.Icon(c, icons.Bot).FontSize(18).TextColor(p.MutedForeground)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
					ui.Text(c, t("role_browse_market")).FontSize(kit.RowFont).SingleLine()
					ui.Text(c, t("role_browse_market_hint")).FontSize(kit.RowFont).TextColor(p.MutedForeground).FillWidth()
				})
				kit.Secondary(c.Key("open-market"), t("role_browse_market")).Disabled(locked).OnClick(func() {
					e.open = false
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
			if liveRole := m.role(e.role.ID); liveRole != nil {
				e.role.BotSkills = liveRole.BotSkills
			}
			ui.Column(c.Key("bot-skills")).FillWidth().Gap(8).Children(func() {
				ui.Row(c.Key("head")).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, t("role_bot_skills_title")).FontSize(kit.RowFont).TextColor(p.Foreground)
					ui.Spacer(c)
					if e.role.ID != "" && !locked {
						kit.Action(c.Key("add-skill"), icons.Plus, t("bot_skill_add"), false).OnClick(func() {
							m.botSkillInstall.stop()
							m.botSkillInstall.open = true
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
					ui.Column(c.Key("rows")).FillWidth().Gap(6).Children(func() {
						for _, sk := range e.role.BotSkills {
							skill := sk
							isPreinstalled := skill.Origin == "" || skill.Origin == string(protocol.RoleSkillOriginPreinstalled)
							ui.Row(c.Key(skill.ID)).FillWidth().Padding(10, 12).Gap(10).AlignItems(ui.Center).Radius(p.Radius).Border(1, p.Border).Background(p.Surface).Children(func() {
								ui.Icon(c, icons.BookOpen).FontSize(14).TextColor(p.MutedForeground).Shrink(0)
								ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
									ui.Row(c.Key("title")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Text(c, skill.Name).FontSize(kit.RowFont).SingleLine().Ellipsis("…")
										if isPreinstalled {
											kit.Badge(c, t("bot_skill_preinstalled"), kit.Neutral).Shrink(0)
										}
									})
									if skill.Description != "" {
										ui.Text(c, skill.Description).FontSize(kit.RowFont).TextColor(p.MutedForeground).FillWidth().MaxLines(2).Ellipsis("…")
									}
								})
								enabled := skill.Enabled
								if m.Live && m.TeamActions != nil && m.TeamActions.ToggleRoleSkill != nil {
									prev := enabled
									ui.Switch(c.Key("toggle"), &enabled).Label(skill.Name).Disabled(locked)
									if enabled != prev {
										m.TeamActions.ToggleRoleSkill(e.role.ID, skill.ID, enabled, func(kit.Outcome) {})
									}
								}
								if !isPreinstalled && !locked && m.Live && m.TeamActions != nil && m.TeamActions.RemoveRoleSkill != nil {
									kit.Action(c.Key("remove"), icons.Trash, t("bot_skill_remove"), false).OnClick(func() {
										m.TeamActions.RemoveRoleSkill(e.role.ID, skill.ID, func(kit.Outcome) {})
									})
								}
							})
						}
					})
				}
			})
		}

	}, func() {
		teamFooter(c, t("role_save"), e.pending, e.locked, func() { e.open = false }, func() {
			m.submitRole(c)
		})
	})
	if !e.open && (e.pending || e.locked) {
		e.open = true
	}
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
	roleID := m.roleEdit.role.ID
	var existing []viewmodel.RoleSkillSummary
	if liveRole := m.role(roleID); liveRole != nil {
		existing = liveRole.BotSkills
	} else {
		existing = m.roleEdit.role.BotSkills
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
	kit.Dialog(c.Key("bot-skill-install"), &st.open, func() {
		kit.DialogHeader(c, t("bot_skill_install_title"))
		kit.DialogBody(c.Key("body")).Grow(1).Shrink(1).Gap(12).Children(func() {
			ui.Row(c.Key("controls")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				kit.Segmented(c, "tab", &st.tab, []string{t("bot_skill_tab_global"), t("bot_skill_tab_market")}, kit.SegmentedProps{}).Shrink(0)
				ui.Spacer(c)
				ui.SearchField(c.Key("query"), &st.query).Placeholder(t("search")).Label(t("search")).Width(160).OnSubmit(func() {
					if st.tab == 1 {
						syncBotSkillMarket(c, m, activeSource, true)
					}
				})
				if st.tab == 1 && len(sources) > 1 {
					locale := c.Locale()
					activeLabel := activeSource
					for _, src := range sources {
						if src.ID == activeSource {
							activeLabel = protocol.LocalizedMarketSourceLabel(src, locale)
							break
						}
					}
					kit.MenuButton(c.Key("source"), "bot-skill-source", func(b ui.Element) {
						kit.Subtle(c, b, kit.SubtleProps{Text: activeLabel, Color: p.Foreground})
					}, func(menu *kit.Menu) {
						for _, src := range sources {
							s := src
							lbl := protocol.LocalizedMarketSourceLabel(s, locale)
							if menu.Item(lbl).Checked(s.ID == activeSource).Chosen() {
								st.sourceID = s.ID
								st.loaded = false
								syncBotSkillMarket(c, m, s.ID, false)
							}
						}
					}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, CheckRight: true})
				}
			})
			isGlobal := st.tab == 0
			if !isGlobal && st.loading && len(st.results) == 0 {
				ui.Row(c.Key("loading")).FillWidth().Height(140).Center().Gap(8).Children(func() {
					kit.BusyAction(c.Key("spin"), t("loading"))
					ui.Text(c, t("loading")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
				})
				return
			}
			if !isGlobal && st.failed && len(st.results) == 0 {
				kit.Result(c, kit.ResultProps{
					Icon:  icons.BookOpen,
					Title: t("unavailable"),
					Card:  true,
					Extra: func() {
						kit.Secondary(c.Key("retry"), t("settings_retry")).OnClick(func() {
							syncBotSkillMarket(c, m, activeSource, true)
						})
					},
				})
				return
			}
			q := strings.ToLower(strings.TrimSpace(st.query))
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
				ui.Scroll(c.Key("scroll")).FillWidth().MaxHeight(340).Children(func() {
					ui.Column(c.Key("items")).FillWidth().Gap(6).Children(func() {
						for _, sk := range filtered {
							item := sk
							installed := hasSkill(item.ID, item.Name)
							busy := st.pending[item.ID]
							ui.Row(c.Key(item.ID)).FillWidth().Padding(10, 12).Gap(10).AlignItems(ui.Center).Radius(p.Radius).Border(1, p.Border).Background(p.Surface).Children(func() {
								ui.Icon(c, icons.BookOpen).FontSize(14).TextColor(p.MutedForeground).Shrink(0)
								ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
									ui.Text(c, item.Name).FontSize(kit.RowFont).SingleLine().Ellipsis("…")
									if item.Description != "" {
										ui.Text(c, item.Description).FontSize(kit.CaptionFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…")
									}
								})
								switch {
								case busy:
									kit.BusyAction(c.Key("busy"), t("market_install"))
								case installed:
									kit.Action(c.Key("done"), icons.CircleCheck, t("market_installed"), true).TextColor(p.Success)
								default:
									kit.Action(c.Key("install"), icons.Download, t("market_install"), false).OnClick(func() {
										if !m.Live || m.TeamActions == nil {
											kit.PreviewNotice(c)
											return
										}
										st.pending[item.ID] = true
										done := func(kit.Outcome) { delete(st.pending, item.ID) }
										if isGlobal && m.TeamActions.InstallRoleSkillFromGlobal != nil {
											m.TeamActions.InstallRoleSkillFromGlobal(roleID, item.ID, done)
										} else if !isGlobal && m.TeamActions.InstallRoleSkillFromMarket != nil {
											m.TeamActions.InstallRoleSkillFromMarket(roleID, item.ID, done)
										} else {
											delete(st.pending, item.ID)
										}
									})
								}
							})
						}
					})
				})
			}
		})
	}).Width(settings.DialogWidth(c, 560)).Label(t("bot_skill_install_title"))
	if !st.open {
		st.stop()
	}
}

func (m *page) submitRole(c *ui.Context) {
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
		kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).Disabled(pending || locked).OnClick(cancel)
		kit.PrimaryBusy(c.Key("ok"), action, false, pending).OnClick(save)
	})
}
