package store

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExecutingBotUsesCapturedActor(t *testing.T) {
	t.Parallel()
	selected := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 2, Name: "Writer"}
	member := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 4, Name: "Reviewer"}
	squad := protocol.TeamReference{ID: protocol.NewTeamID(), Revision: 1}
	roster := protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Profiles: []protocol.RoleProfile{selected, member}}
	check := func(t *testing.T, inv *AgentInvocation, want protocol.RoleID) {
		t.Helper()
		if got := inv.ExecutingBot(); got != want {
			t.Fatalf("executing Bot = %v, want %v", got, want)
		}
	}

	t.Run("selection requires more than membership", func(t *testing.T) {
		inv := &AgentInvocation{}
		inv.Turn.Roles = roster
		check(t, inv, protocol.RoleID{})
		inv.Turn.Roles.Profiles = []protocol.RoleProfile{selected}
		check(t, inv, protocol.RoleID{})
		inv.Turn.Roles.SelectedRole = selected.ID
		check(t, inv, selected.ID)
	})
	t.Run("child owns its turn", func(t *testing.T) {
		parent := &protocol.Delegation{}
		inv := &AgentInvocation{ChildRole: &member}
		inv.Session.Delegation = &parent
		inv.Turn.Roles = roster
		inv.Turn.Roles.SelectedRole = selected.ID
		check(t, inv, member.ID)
		inv.ChildRole = nil
		check(t, inv, protocol.RoleID{})
	})
	t.Run("project assignment uses its captured revision", func(t *testing.T) {
		inv := &AgentInvocation{ProjectTask: &protocol.ProjectTaskWork{Role: &protocol.RoleReference{ID: member.ID, Revision: member.Revision}}}
		inv.Turn.Roles = roster
		check(t, inv, member.ID)
		inv.ProjectTask.Role.Revision++
		check(t, inv, protocol.RoleID{})
	})
	t.Run("squad coordinates on its own", func(t *testing.T) {
		inv := &AgentInvocation{}
		inv.Turn.Roles = roster
		inv.Turn.Roles.Team = &squad
		check(t, inv, protocol.RoleID{})
		inv.ProjectTask = &protocol.ProjectTaskWork{Team: &protocol.TeamSelection{ID: squad.ID, Revision: &squad.Revision}}
		check(t, inv, protocol.RoleID{})
	})
	t.Run("only the addressed discussion participant executes", func(t *testing.T) {
		inv := &AgentInvocation{}
		inv.Run.Kind = protocol.ConversationRunKindTask
		inv.Session.Association = &protocol.ConversationAssociation{Namespace: "fixture", Kind: protocol.GroupChatAssociationKind, ID: "room"}
		inv.Turn.Roles = roster
		inv.Turn.Roles.SelectedRole = selected.ID
		inv.Turn.Roles.ReplySpeaker = member.Name
		reference := protocol.RoleReference{ID: member.ID, Revision: member.Revision}
		inv.Message.References = []protocol.ConversationReference{{Label: "@another name", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: &reference}}}
		check(t, inv, member.ID)
		reference.Revision++
		check(t, inv, protocol.RoleID{})
		reference.Revision = member.Revision
		inv.Turn.Roles.ReplySpeaker = selected.Name
		check(t, inv, protocol.RoleID{})
		inv.Turn.Roles.ReplySpeaker = member.Name
		inv.Message.References = nil
		check(t, inv, protocol.RoleID{})
	})
}
