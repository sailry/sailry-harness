package desktop

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func flowEditor(c *ui.Context, m *page, e *teamEditor) {
	d := &e.team
	if len(d.Members) == 0 && len(d.Flow) == 0 {
		return
	}
	t := func(key string) string { return i18n.T(c, key) }
	members := make([]kit.SelectOption, 0, len(d.Members))
	for _, id := range d.Members {
		if r := m.role(id); r != nil {
			members = append(members, kit.SelectOption{Value: id, Label: r.Name})
		}
	}
	leadOptions := append([]kit.SelectOption{{Label: t("team_implicit_lead")}}, members...)
	hint := ""
	if lead := m.role(d.LeadRole); d.LeadRole != "" && lead != nil && lead.ReadOnly {
		hint = t("team_readonly_lead_hint")
	}
	kit.Field(c, "captain", t("team_captain"), hint, func() {
		selected := d.LeadRole
		field, changed := kit.SelectField(c, "squad-captain", &selected, kit.SelectProps{Label: t("team_captain"), Options: leadOptions, Disabled: len(members) == 0})
		field.FillWidth()
		if changed {
			d.LeadRole = selected
		}
	})
	kinds := []string{"implement", "review", "test"}
	types := make([]kit.SelectOption, 0, len(kinds))
	for _, kind := range kinds {
		types = append(types, kit.SelectOption{Value: kind, Label: t("team_step_" + kind)})
	}
	kit.Field(c, "flow", t("team_flow"), "", func() {
		ui.Column(c).Gap(8).FillWidth().Children(func() {
			for i, step := range d.Flow {
				ui.Row(c.Key(i)).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					key := strconv.Itoa(i)
					field, changed := kit.SelectField(c.Key("kind"), "squad-step-type-"+key, &step.Kind, kit.SelectProps{Label: t("team_step_kind"), Options: types})
					field.Width(133)
					if changed {
						d.Flow[i].Kind = step.Kind
					}
					field, changed = kit.SelectField(c.Key("worker"), "squad-step-bot-"+key, &step.Role, kit.SelectProps{Label: t("team_step_bot"), Options: members, Disabled: len(members) == 0})
					field.Grow(1).MinWidth(0)
					if changed {
						d.Flow[i].Role = step.Role
					}
					kit.IconButton(c.Key("up"), icons.ArrowUp, t("team_step_up"), 24, false).Disabled(i == 0).OnClick(func() { d.Flow[i-1], d.Flow[i] = d.Flow[i], d.Flow[i-1] })
					kit.IconButton(c.Key("down"), icons.ArrowDown, t("team_step_down"), 24, false).Disabled(i+1 == len(d.Flow)).OnClick(func() { d.Flow[i+1], d.Flow[i] = d.Flow[i], d.Flow[i+1] })
					kit.IconButton(c.Key("remove"), icons.Trash, t("team_step_remove"), 24, false).OnClick(func() { d.Flow = slices.Delete(d.Flow, i, i+1) })
				})
			}
			kit.Secondary(c.Key("add"), t("team_step_add")).Disabled(len(d.Members) == 0).OnClick(func() {
				n := len(d.Flow)
				d.Flow = append(d.Flow, viewmodel.TeamFlowStep{Kind: kinds[min(n, len(kinds)-1)], Role: d.Members[min(n, len(d.Members)-1)]})
			})
		})
	})
	if len(d.Flow) > 0 {
		kit.Field(c, "rounds", t("team_max_rounds"), "", func() {
			rounds := float64(d.MaxRounds)
			if rounds == 0 {
				rounds = 3
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.StepSlider(c.Key("slider"), &rounds, 1, 10, 1).Label(t("team_max_rounds")).Grow(1).Changed() {
					d.MaxRounds = int(rounds)
				}
				ui.Textf(c, "%.0f", rounds).FontSize(14)
			})
		})
	}
}

func removeSquadMember(team *viewmodel.Team, i int) {
	removed := team.Members[i]
	team.Members = slices.Delete(team.Members, i, i+1)
	if team.LeadRole == removed {
		team.LeadRole = ""
	}
	for j, step := range team.Flow {
		if step.Role == removed {
			team.Flow[j].Role = ""
		}
	}
}

func validSquadFlow(team viewmodel.Team) bool {
	if team.LeadRole != "" && !slices.Contains(team.Members, team.LeadRole) {
		return false
	}
	if len(team.Flow) == 0 {
		return true
	}
	if team.Flow[0].Kind != "implement" || team.MaxRounds < 0 || team.MaxRounds > 10 {
		return false
	}
	for _, step := range team.Flow {
		if !slices.Contains(team.Members, step.Role) {
			return false
		}
	}
	return true
}

func (m *page) previewTeamTemplate(template protocol.TeamTemplate) {
	d := viewmodel.Team{Key: template.Key, Name: template.Name, Description: template.Description}
	for _, draft := range template.Roles {
		idx := slices.IndexFunc(m.Roles, func(r viewmodel.Role) bool { return r.Key == draft.Key })
		if idx < 0 {
			m.saveRole(viewmodel.Role{Key: draft.Key, Name: draft.Name, Description: draft.Description, Instructions: draft.Instructions, ReadOnly: draft.ReadOnly, Skills: draft.Skills, MaxTurns: draft.MaxTurns})
			idx = len(m.Roles) - 1
		}
		d.Members = append(d.Members, m.Roles[idx].ID)
	}
	d.LeadRole = d.Members[0]
	for i, kind := range template.FlowKinds {
		d.Flow = append(d.Flow, viewmodel.TeamFlowStep{Role: d.Members[i], Kind: string(kind)})
	}
	m.saveTeam(d)
}
