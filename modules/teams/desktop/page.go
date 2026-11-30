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
			return m.teamEdit.open || m.roleEdit.open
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

type editors struct {
	openTemplates bool
	teamEdit      teamEditor
	roleEdit      roleEditor
	teamRemoving  string
	roleRemoving  string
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
	key, label, description, prompt, modelHint string
	readOnly                                   bool
}

var rolePresets = []rolePreset{
	{"plan", "role_preset_plan", "role_plan_description", "role_prompt_plan", "role_model_hint_plan", true},
	{"design", "role_preset_design", "role_design_description", "role_prompt_design", "role_model_hint_design", false},
	{"implement", "role_preset_implement", "role_implement_description", "role_prompt_implement", "role_model_hint_implement", false},
	{"test", "role_preset_test", "role_test_description", "role_prompt_test", "role_model_hint_test", false},
	{"review", "role_preset_review", "role_review_description", "role_prompt_review", "role_model_hint_review", true},
	{"debug", "role_preset_debug", "role_debug_description", "role_prompt_debug", "role_model_hint_debug", true},
	{"docs", "role_preset_docs", "role_docs_description", "role_prompt_docs", "role_model_hint_docs", false},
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

func (e *roleEditor) modelHint() string {
	if e.preset.key != "" {
		return e.preset.modelHint
	}
	for _, preset := range rolePresets {
		if preset.key == e.role.Key {
			return preset.modelHint
		}
	}
	switch e.role.Key {
	case "explore":
		return "role_model_hint_explore"
	case "research":
		return "role_model_hint_research"
	}
	return ""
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
		m.tab, m.openTemplates = 1, true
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
		m.tab, m.roleEdit = 1, roleEditor{open: true, role: bot}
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
		m.tab, m.teamEdit = 0, teamEditor{open: true, hadGroupLead: squad.GroupLead != "", team: squad}
	default:
		return false
	}
	return true
}

func (m *page) render(c *ui.Context, showDialogs bool) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	empty := len(m.Roles) == 0 && (m.tab == 1 || len(m.Teams) == 0)
	ui.Column(c.Key("teams")).Gap(16).Children(func() {
		ui.Row(c.Key("bar")).Gap(12).Children(func() {
			kit.Segmented(c, "tabs", &m.tab, []string{t("teams_groups"), t("teams_roles")}, kit.SegmentedProps{}).Label(t("settings_teams"))
			ui.Spacer(c)
			if empty && m.tab == 1 {
				return
			}
			if !empty {
				m.templates(c)
			}
			label := t("team_new")
			if m.tab == 1 {
				label = t("role_new")
			}
			settings.IconButton(c, "new", icons.Plus, label, true, false).OnClick(func() {
				if m.tab == 0 {
					m.teamEdit = teamEditor{open: true, team: viewmodel.Team{DraftID: protocol.NewTeamID().String()}}
				} else {
					m.roleEdit = roleEditor{open: true}
				}
			})
		})
		if empty {
			kit.Result(c, kit.ResultProps{Icon: icons.Bot, Title: t("teams_roles_empty"), Card: true, Extra: func() {
				kit.PrimaryBusy(c.Key("new-bot"), t("role_new"), false, false).OnClick(func() { m.roleEdit = roleEditor{open: true} })
				m.templates(c)
			}})
		} else if m.tab == 0 {
			teamRows(c, m)
		} else {
			roleRows(c, m)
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
				m.TeamActions.RemoveTeam(*tm, func(outcome kit.Outcome) {
					if outcome != kit.Done {
						return
					}
					if drafts.teamEdit.team.ID == id {
						drafts.teamEdit.open = false
					}
					if drafts.teamRemoving == id {
						drafts.teamRemoving = ""
					}
				})
			} else {
				m.Teams = slices.DeleteFunc(m.Teams, func(x viewmodel.Team) bool { return x.ID == tm.ID })
				drafts.teamEdit.open = false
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
				m.TeamActions.RemoveRole(*r, func(outcome kit.Outcome) {
					if outcome == kit.Done && drafts.roleRemoving == id {
						drafts.roleRemoving = ""
					}
				})
			} else {
				m.Roles = slices.DeleteFunc(m.Roles, func(x viewmodel.Role) bool { return x.ID == r.ID })
				for i := range m.Teams {
					m.Teams[i].Members = slices.DeleteFunc(m.Teams[i].Members, func(id string) bool { return id == r.ID })
					if m.Teams[i].GroupLead == r.ID {
						m.Teams[i].GroupLead = ""
					}
					delete(m.Teams[i].MemberModels, r.ID)
				}
				kit.Toast(c, kit.Done, t("teams_role_deleted"))
			}
		}
		if !open {
			drafts.roleRemoving = ""
		}
	}
}

// A template is installed with the same revision-checked save as a new Bot.
func (m *page) templates(c *ui.Context) {
	if m.openTemplates {
		kit.OpenMenu(c, "bot-templates", true)
		m.openTemplates = false
	}
	label := i18n.T(c, "role_templates")
	kit.MenuButton(c.Key("templates"), "bot-templates", func(b ui.Element) {
		kit.SecondaryLook(c, b.Label(label).Disabled(m.Live && m.TeamActions == nil)).Children(func() { ui.Text(c, label).FontSize(14) })
	}, func(menu *kit.Menu) {
		for _, template := range protocol.RoleTemplates() {
			installed := slices.ContainsFunc(m.Roles, func(r viewmodel.Role) bool { return r.Key == template.Key })
			if menu.Item(template.Name).Description(template.Description).Disabled(installed).Chosen() {
				m.tab = 1
				m.roleEdit = roleEditor{open: true, role: viewmodel.Role{
					Key: template.Key, Name: template.Name, Description: template.Description, Instructions: template.Instructions,
					ReadOnly: template.ReadOnly, Skills: template.Skills, MaxTurns: template.MaxTurns,
				}}
				m.submitRole(c)
			}
		}
		for _, template := range protocol.TeamTemplates() {
			installed := slices.ContainsFunc(m.Teams, func(tm viewmodel.Team) bool { return tm.Key == template.Key })
			label := i18n.T(c, "team_template_"+strings.TrimSuffix(template.Key, "-squad"))
			if menu.Item(label).Disabled(installed || m.Live && (m.TeamActions == nil || m.TeamActions.InstallTeamTemplate == nil)).Chosen() {
				if m.Live {
					m.TeamActions.InstallTeamTemplate(template.Key, func(out kit.Outcome) {
						if out == kit.Done {
							m.tab = 0
						}
					})
				} else {
					m.previewTeamTemplate(template)
					m.tab = 0
				}
			}
		}
	})
}

func (m *page) team(id string) *viewmodel.Team {
	for i := range m.Teams {
		if id != "" && m.Teams[i].ID == id {
			return &m.Teams[i]
		}
	}
	return nil
}

// teamRows is the Default team, then the saved teams, each with its members'
// marks; clicking opens the editor.
func teamRows(c *ui.Context, m *page) {
	p := theme.Of(c)
	row := func(key, name, desc, avatar string, builtin bool, members []string, open func()) {
		kit.Bleed(c, "row:"+key, func() {
			b := ui.ButtonBase(c.Key(key)).Label(name).Padding(12, 16).Margin(0, -16).Gap(12).Justify(ui.Start).Cursor(ui.CursorPointer).OnClick(open)
			if b.Hovered() {
				b.Background(p.Hover)
			}
			b.Children(func() {
				var faces []string
				for _, id := range members {
					if r := m.role(id); r != nil {
						faces = append(faces, kit.MemberAvatar(r.ID, r.Avatar))
					}
				}
				kit.MediaRow(c, name, desc, func() { kit.SquadAvatar(c, key, faces, kit.TileSize) }, func() {
					if builtin {
						kit.Tag(c, i18n.T(c, "team_builtin"))
					}
				})
			})

		})
	}
	kit.Card(c, func() {
		all := make([]string, len(m.Roles))
		for i, r := range m.Roles {
			all[i] = r.ID
		}
		if len(all) != 0 {
			row("default", i18n.T(c, "team_default"), i18n.T(c, "team_default_description"), "", true, all, func() {
				m.teamEdit = teamEditor{open: true, def: true, team: viewmodel.Team{Name: i18n.T(c, "team_default"), Members: all}}
			})
		}
		for i := range m.Teams {
			tm := &m.Teams[i]
			row(tm.ID, tm.Name, tm.Description, tm.Avatar, false, tm.Members, func() {
				if tm.ConfigurationReadOnly {
					return
				}
				x := cloneTeamView(*tm)
				m.teamEdit = teamEditor{open: true, hadGroupLead: x.GroupLead != "", team: x}
			})
		}
	})
}

// roleRows is each role with its model, and its edit and delete actions.
func roleRows(c *ui.Context, m *page) {
	kit.Card(c, func() {
		for i := range m.Roles {
			r := &m.Roles[i]
			var tags []string
			if r.ReadOnly {
				tags = append(tags, i18n.T(c, "teams_read_only"))
			}
			if r.ConfigurationReadOnly {
				tags = append(tags, i18n.T(c, "configuration_follow_from_source"))
			}
			kit.Entry(c, r.ID, func() {
				kit.MediaRow(c, r.Name, m.modelSummary(c, r.Model, "role_inherit"), func() { kit.RoleAvatar(c, r.ID, r.Avatar, kit.TileSize) }, func() { kit.Tags(c, tags...) })
			}, nil, func() {
				kit.Action(c.Key("edit"), icons.Pencil, i18n.T(c, "settings_edit"), false).Disabled(r.ConfigurationReadOnly).OnClick(func() { m.roleEdit = roleEditor{open: true, role: *r} })
				kit.Action(c.Key("delete"), icons.Trash, i18n.T(c, "settings_delete"), false).Disabled(r.ConfigurationReadOnly).OnClick(func() { m.roleRemoving = r.ID })
			})
		}
	})
}

// modelField is the model select of "" (labeled follow) and the channels'
// models, its efforts after Auto beside them in its popover, with one
// select per feature the model declares after it. Another model starts
// from Auto. A feature follows (Auto, features nil), is off (absent from
// the map) or takes one of its options.
func modelField(c *ui.Context, m *page, key, label, follow string, model, effort *string, features *map[string]string) {
	kit.Field(c, key, label, "", func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			kit.ModelSelect(c.Key("model"), kit.ModelSelectProps{Label: label, None: i18n.T(c, follow), Models: m.TeamModelOptions,
				Model: *model, Effort: *effort, AutoEffort: i18n.T(c, "role_effort_inherit"),
				OnChange: func(id, level string) {
					if id != *model {
						level, *features = "", nil
					}
					*model, *effort = id, level
				}}).Grow(1)
			_, selected := m.roleChannelModel(*model)
			if selected == nil {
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
							if _, selected := m.roleChannelModel(mm.Model); selected != nil && len(selected.Features) > 0 {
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
			if !e.def && e.team.ID != "" {
				kit.Secondary(c.Key("duplicate"), t("team_duplicate")).Disabled(e.pending || e.locked).OnClick(func() {
					x := cloneTeamView(e.team)
					x.ID, x.DraftID, x.Key, x.Name, x.Revision = "", protocol.NewTeamID().String(), "", t("team_copy_name", "name", x.Name), 0
					e.team = x
					e.hadGroupLead = false
					e.seededLeadModel = false
				})
				kit.Danger(c.Key("delete"), t("team_delete")).Disabled(e.pending || e.locked).OnClick(func() { m.teamRemoving = e.team.ID })
			}
			ui.Spacer(c)
			if e.def {
				kit.Secondary(c.Key("close"), t("close")).OnClick(func() { e.open = false })
				return
			}
			kit.Secondary(c.Key("cancel"), t("settings_cancel")).Disabled(e.pending || e.locked).OnClick(func() { e.open = false })
			action := t("settings_save")
			if e.team.ID == "" {
				action = t("team_create")
			}
			kit.PrimaryBusy(c.Key("ok"), action, false, e.pending).OnClick(func() {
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
				kit.Field(c, "presets", t("role_presets"), "", func() {
					ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
						for _, pr := range rolePresets {
							kit.Secondary(c.Key(pr.key), t(pr.label)).Height(28).Disabled(locked).OnClick(func() {
								e.role.Name, e.role.Description, e.role.Instructions = t(pr.label), t(pr.description), t(pr.prompt)
								if e.role.Key == "" || e.role.Key == e.preset.key {
									e.role.Key = pr.key
								}
								if !e.readOnlyEdited {
									e.role.ReadOnly = pr.readOnly
								}
								e.preset = pr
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
			ui.Column(c.Key("model-wrap")).Gap(8).Disabled(locked).Children(func() {
				modelField(c, m, "model", t("teams_model"), "role_inherit", &e.role.Model, &e.role.Effort, &e.role.Features)
				if hint := e.modelHint(); hint != "" {
					ui.Text(c, t(hint)).FontSize(c.Theme().FontSize).TextColor(theme.Of(c).MutedForeground)
				}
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
