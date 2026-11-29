package desktop

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSquadTemplateAndBotMemoryEditor(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Roles = nil
	m.Teams = nil
	template := protocol.TeamTemplates()[1]
	m.previewTeamTemplate(template)
	squad := m.Teams[0]
	if len(squad.Flow) != 3 || squad.LeadRole != squad.Members[0] || !validSquadFlow(squad) {
		t.Fatal(squad)
	}
	member := squad.Members[1]
	squad.Members, squad.Flow = slices.Clone(squad.Members), slices.Clone(squad.Flow)
	removeSquadMember(&squad, 1)
	if validSquadFlow(squad) || squad.Flow[1].Role != "" {
		t.Fatal("removing a member silently selected another Bot")
	}
	squad.Flow[1].Role = squad.Members[0]
	if !validSquadFlow(squad) {
		t.Fatal("reassigning the step did not restore the workflow")
	}
	m.openMemory(*m.role(member))
	e := m.memory
	e.draft = "Original note"
	m.changeMemory(e, false)
	e.draft = "Updated note"
	m.changeMemory(e, false)
	m.openMemory(viewmodel.Role{ID: "another", Name: "Other"})
	if m.memory.draft != "" {
		t.Fatal("editor leaked a Bot notebook")
	}
	m.openMemory(*m.role(member))
	e = m.memory
	if e.draft != "Updated note" || !e.note.CanUndo {
		t.Fatal("notebook edits disappeared on close")
	}
	m.changeMemory(e, true)
	if e.draft != "Original note" {
		t.Fatal("undo did not restore the previous note")
	}
}
