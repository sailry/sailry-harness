package desktop

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSquadTemplateReassignsRemovedMembers(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Roles = nil
	m.Teams = nil
	template := protocol.TeamTemplates()[1]
	m.previewTeamTemplate(template)
	squad := m.Teams[0]
	if len(squad.Flow) != 3 || squad.LeadRole != squad.Members[0] || !validSquadFlow(squad) {
		t.Fatal(squad)
	}
	squad.Members, squad.Flow = slices.Clone(squad.Members), slices.Clone(squad.Flow)
	removeSquadMember(&squad, 1)
	if validSquadFlow(squad) || squad.Flow[1].Role != "" {
		t.Fatal("removing a member silently selected another Bot")
	}
	squad.Flow[1].Role = squad.Members[0]
	if !validSquadFlow(squad) {
		t.Fatal("reassigning the step did not restore the workflow")
	}
}
