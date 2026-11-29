package desktop

import (
	"slices"

	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// removeSquadMember drops the member at i from the draft.
func removeSquadMember(team *viewmodel.Team, i int) {
	team.Members = slices.Delete(team.Members, i, i+1)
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
	m.saveTeam(d)
}
