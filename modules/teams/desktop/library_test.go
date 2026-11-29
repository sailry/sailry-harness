package desktop

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/kit"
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

func TestBotMemoryRefreshRetainsNewerDraftAndScope(t *testing.T) {
	m := pageFor(settings.New().Model)
	m.Live = true
	role := protocol.NewRoleID()
	other := protocol.NewRoleID()
	var refresh func(protocol.BotMemory, kit.Outcome)
	m.TeamActions = &settings.TeamActions{
		ReadBotMemory: func(id string, done func(protocol.BotMemory, kit.Outcome)) {
			r, err := protocol.ParseRoleID(id)
			if err != nil {
				t.Fatal(err)
			}
			done(protocol.BotMemory{Role: r, Revision: 1, Text: "Current"}, kit.Done)
		},
		SaveBotMemory: func(_ protocol.BotMemory, _ string, done func(protocol.BotMemory, kit.Outcome)) {
			refresh = done
		},
	}
	m.openMemory(viewmodel.Role{ID: role.String()})
	e := m.memory
	e.draft = "Submitted"
	m.changeMemory(e, false)
	e.draft = "New edit"
	refresh(protocol.BotMemory{Role: role, Revision: 2, Text: "Submitted", CanUndo: true}, kit.Done)
	if e.draft != "New edit" || e.note.Revision != 2 {
		t.Fatal("refresh replaced a more recent edit", e)
	}
	m.changeMemory(e, false)
	refresh(protocol.BotMemory{}, kit.Conflict)
	if !e.conflict || e.draft != "New edit" || e.pending {
		t.Fatal("a conflicting reread discarded the draft")
	}
	m.loadMemory(e, true)
	m.changeMemory(e, false)
	m.openMemory(viewmodel.Role{ID: other.String()})
	refresh(protocol.BotMemory{Role: role, Revision: 3, Text: "Private note"}, kit.Done)
	if m.memory.note.Role != other || m.memory.draft != "Current" {
		t.Fatal("a late write or reread restored another Bot's notebook", m.memory)
	}
}
