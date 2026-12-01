package desktop

import (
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
	"github.com/sailry/sailry-harness/internal/protocol"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section:    settings.Teams,
		OpenEditor: func(m *settings.Model, kind, id string) bool { return pageFor(m).openRosterEditor(kind, id) },
		Group:      "settings_group_ai",
		Icon:       icons.Users,
		Order:      155,
		Render:     func(c *ui.Context, s *settings.State) { pageFor(s.Model).render(c, s.Floating == nil) },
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
	tab int
	*editors
}

const (
	tabBots   = 0
	tabGroups = 1
)

type editors struct {
	openTemplates bool
	teamEdit      teamEditor
	roleEdit      roleEditor
	teamRemoving  string
	roleRemoving  string
	teamDeleting  string
	roleDeleting  string
}

func pageFor(m *settings.Model) *page {
	state, ok := m.TeamPageState.(*pageState)
	if !ok {
		state = &pageState{editors: &editors{}}
		m.TeamPageState = state
	}
	return &page{Model: m, pageState: state}
}

// CloseDialogs detaches the previous Node's drafts from pending callbacks.
func (s *pageState) CloseDialogs() { s.editors = &editors{} }

type rolePreset struct {
	key, label, description, prompt, avatar string
	readOnly                                bool
}

var rolePresets = []rolePreset{
	{"assistant", "role_preset_assistant", "role_assistant_description", "role_prompt_assistant", "ow-bear-panda", false},
	{"engineer", "role_preset_engineer", "role_engineer_description", "role_prompt_engineer", "ow-fox-orange", false},
	{"architect", "role_preset_architect", "role_architect_description", "role_prompt_architect", "ow-owl-barn", true},
	{"designer", "role_preset_designer", "role_designer_description", "role_prompt_designer", "ow-cat-siamese", false},
	{"reviewer", "role_preset_reviewer", "role_reviewer_description", "role_prompt_reviewer", "ow-dog-husky", true},
	{"writer", "role_preset_writer", "role_writer_description", "role_prompt_writer", "ow-rabbit-lop", false},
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
	preset          rolePreset
	readOnlyEdited  bool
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
		ui.Row(c.Key("bar")).Gap(12).Children(func() {
			kit.Segmented(c, "tabs", &m.tab, []string{t("teams_roles"), t("teams_groups")}, kit.SegmentedProps{}).Label(t("settings_teams"))
			ui.Spacer(c)
			if m.tab == tabBots {
				if botsEmpty {
					return
				}
				settings.IconButton(c, "new", icons.Plus, t("role_new"), true, false).OnClick(func() {
					m.roleEdit = roleEditor{open: true}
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
					kit.PrimaryBusy(c.Key("new-bot"), t("role_new"), false, false).OnClick(func() { m.roleEdit = roleEditor{open: true} })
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

// teamRows lists saved groups with member portraits and a unified vertical menu.
func teamRows(c *ui.Context, m *page) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	kit.Card(c, func() {
		for i := range m.Teams {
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
			kit.Entry(c, tm.ID, func() {
				row := kit.MediaRow(c, tm.Name, desc, func() { kit.SquadAvatar(c, tm.ID, faces, kit.TileSize) }, func() { kit.Tags(c, tags...) })
				if !tm.ConfigurationReadOnly && !busy {
					row.Cursor(ui.CursorPointer).OnClick(open)
				}
			}, nil, func() {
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

// roleRows lists each Bot with its model and a unified vertical menu.
func roleRows(c *ui.Context, m *page) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	kit.Card(c, func() {
		for i := range m.Roles {
			r := m.Roles[i]
			busy := m.roleDeleting == r.ID
			var tags []string
			if r.ReadOnly {
				tags = append(tags, t("teams_read_only"))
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
			kit.Entry(c, r.ID, func() {
				row := kit.MediaRow(c, r.Name, m.modelSummary(c, r.Model, "role_inherit"), func() { kit.RoleAvatar(c, r.ID, r.Avatar, kit.TileSize) }, func() { kit.Tags(c, tags...) })
				if !r.ConfigurationReadOnly && !busy {
					row.Cursor(ui.CursorPointer).OnClick(open)
				}
			}, nil, func() {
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
	kit.Dialog(c.Key("team-editor"), &e.open, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("body")).Grow(1).Shrink(1).Gap(16).Disabled(e.pending || e.locked).Children(func() {
			if e.def {
				ui.Text(c, t("team_default_description")).FontSize(14).TextColor(theme.Of(c).MutedForeground)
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
						b.Label(t("team_group_lead")).FillWidth().Height(36).PaddingX(12).Gap(8).Radius(p.Radius).
							Border(1, p.Border).Background(p.Surface).AlignItems(ui.Center).Disabled(disabled)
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
								ui.Text(c, leadRole.Name).FontSize(14).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							} else {
								ui.Text(c, t("team_group_lead_none")).FontSize(14).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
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
					if r.ReadOnly {
						row.Tags = append(row.Tags, t("teams_read_only"))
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
	}).Width(settings.DialogWidth(c, 600)).Label(title)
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

// roleDialog is presets for a new role, name and identifier side by side,
// description, model, read-only and the instructions.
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
	kit.Dialog(c.Key("role-editor"), &e.open, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("body")).Grow(1).Shrink(1).Gap(16).Children(func() {
			if e.role.ID == "" {
				p := theme.Of(c)
				kit.Field(c, "presets", t("role_presets"), "", func() {
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						for row := 0; row < len(rolePresets); row += 2 {
							ui.Row(c.Key(row)).FillWidth().Gap(8).Children(func() {
								for col := 0; col < 2 && row+col < len(rolePresets); col++ {
									pr := rolePresets[row+col]
									selected := e.preset.key == pr.key
									card := ui.ButtonBase(c.Key(pr.key)).
										Label(t(pr.label)).
										Grow(1).Basis(0).MinWidth(0).
										Padding(10, 12).
										Radius(p.Radius).
										Gap(10).
										AlignItems(ui.Center).
										Justify(ui.Start).
										Cursor(ui.CursorPointer).
										Disabled(locked).
										OnClick(func() {
											e.role.Name, e.role.Description, e.role.Instructions = t(pr.label), t(pr.description), t(pr.prompt)
											if e.role.Key == "" || e.role.Key == e.preset.key {
												e.role.Key = pr.key
											}
											if e.role.Avatar == "" || e.role.Avatar == e.preset.avatar {
												e.role.Avatar = pr.avatar
											}
											if !e.readOnlyEdited {
												e.role.ReadOnly = pr.readOnly
											}
											e.preset = pr
										})
									switch {
									case selected:
										card.Background(p.Hover).Border(1, p.Primary)
									case card.Hovered():
										card.Background(p.Hover).Border(1, p.Border)
									default:
										card.Background(p.Surface).Border(1, p.Border)
									}
									card.Children(func() {
										kit.RoleAvatar(c, pr.key, pr.avatar, 32)
										ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
											ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
												ui.Text(c, t(pr.label)).FontSize(kit.RowFont).TextColor(p.SurfaceForeground).SingleLine().Ellipsis("...")
												if pr.readOnly {
													kit.Tag(c, t("teams_read_only"))
												}
											})
											ui.Text(c, t(pr.description)).FontSize(kit.CaptionFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("...")
										})
									})
								}
							})
						}
					})
				})
			}
			ui.Row(c.Key("pair")).Gap(16).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Basis(0).Children(func() {
					kit.Field(c, "name", t("settings_name"), "", func() {
						ui.TextInput(c.Key("input"), &e.role.Name).Label(t("settings_name")).Placeholder(t("form_name_hint")).FillWidth().Disabled(locked)
					})
				})
				ui.Column(c).Grow(1).Basis(0).Children(func() {
					kit.Field(c, "key", t("role_id"), "", func() {
						ui.TextInput(c.Key("input"), &e.role.Key).Label(t("role_id")).Placeholder(t("teams_key_hint")).FillWidth().Disabled(locked)
					})
				})
			})
			kit.Field(c, "avatar", t("role_avatar"), "", func() {
				kit.BotAvatarPicker(c, "picker", &e.role.Avatar, kit.BotAvatarPickerProps{
					Label: t("role_avatar"), None: t("role_avatar_none"), Shuffle: t("role_avatar_shuffle"),
					Default: protocol.BotAvatarFor(e.role.ID), Disabled: locked,
				})
			})
			kit.Field(c, "description", t("teams_description"), t("role_description_hint"), func() {
				ui.TextInput(c.Key("input"), &e.role.Description).Label(t("teams_description")).Placeholder(t("role_description_placeholder")).FillWidth().Disabled(locked)
			})
			ui.Column(c.Key("model-wrap")).Disabled(locked).Children(func() {
				modelField(c, m, "model", t("teams_model"), "role_inherit", &e.role.Model, &e.role.Effort, &e.role.Features)
			})
			ui.Row(c.Key("read-only")).Gap(8).Children(func() {
				ui.Text(c, t("teams_read_only")).FontSize(14).Grow(1)
				if ui.Switch(c.Key("switch"), &e.role.ReadOnly).Label(t("teams_read_only")).Disabled(locked).Changed() {
					e.readOnlyEdited = true
				}
			})
			kit.Field(c, "instructions", t("role_instructions"), "", func() {
				ui.TextArea(c.Key("input"), &e.role.Instructions).Label(t("role_instructions")).FillWidth().MinHeight(120).Disabled(locked)
			})
		})
		teamFooter(c, t("role_save"), e.pending, e.locked, func() { e.open = false }, func() {
			m.submitRole(c)
		})
	}).Width(settings.DialogWidth(c, 600)).Label(title)
	if !e.open && (e.pending || e.locked) {
		e.open = true
	}
}

func (m *page) submitRole(c *ui.Context) {
	e := &m.roleEdit
	if e.pending {
		return
	}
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
