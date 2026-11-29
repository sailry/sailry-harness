package desktop

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRemoveMemberFromTemplateSquad(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Roles = nil
	m.Teams = nil
	template := protocol.TeamTemplates()[1]
	m.previewTeamTemplate(template)
	squad := m.Teams[0]
	if len(squad.Members) != 3 {
		t.Fatal(squad)
	}
	member := squad.Members[1]
	squad.Members = slices.Clone(squad.Members)
	removeSquadMember(&squad, 1)
	if len(squad.Members) != 2 || slices.Contains(squad.Members, member) {
		t.Fatal(squad.Members)
	}
}
