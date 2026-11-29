package store

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExecutingBotUsesCapturedActor(t *testing.T) {
	t.Parallel()
	lead, worker := protocol.NewRoleID(), protocol.NewRoleID()
	inv := &AgentInvocation{}
	inv.Turn.Roles = protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Profiles: []protocol.RoleProfile{{ID: lead}, {ID: worker}}}
	if id := inv.ExecutingBot(); id != (protocol.RoleID{}) {
		t.Fatal("catalog-only Bot received a memory", id)
	}
	inv.Turn.Roles.Profiles = inv.Turn.Roles.Profiles[:1]
	if id := inv.ExecutingBot(); id != (protocol.RoleID{}) {
		t.Fatal("a one-Bot catalog disclosed its memory", id)
	}
	inv.Turn.Roles.SelectedRole = lead
	if id := inv.ExecutingBot(); id != lead {
		t.Fatal("missing explicitly selected Bot's memory", id)
	}
	inv.Turn.Roles.SelectedRole = protocol.RoleID{}
	inv.Turn.Roles.Team = &protocol.TeamReference{ID: protocol.NewTeamID(), Revision: 1}
	inv.Turn.Roles.Lead = lead
	if id := inv.ExecutingBot(); id != (protocol.RoleID{}) {
		t.Fatal("ordinary roster selection disclosed its captain's memory", id)
	}
	inv.Turn.Roles.FlowStep = &protocol.TeamFlowStep{Role: lead}
	if id := inv.ExecutingBot(); id != lead {
		t.Fatal("wrong squad captain", id)
	}
	inv.Turn.Roles.FlowStep = &protocol.TeamFlowStep{Kind: protocol.TeamFlowReview, Role: worker}
	if id := inv.ExecutingBot(); id != worker {
		t.Fatal("wrong step memory", id)
	}
	inv.Turn.Roles.FlowStep = nil
	delegation := new(protocol.Delegation)
	inv.Session.Delegation = &delegation
	inv.Turn.Roles.SelectedRole = lead
	inv.ChildRole = &protocol.RoleProfile{ID: worker}
	if id := inv.ExecutingBot(); id != worker {
		t.Fatal("delegated Bot received its parent's memory", id)
	}
	inv.ChildRole = nil
	if id := inv.ExecutingBot(); id != (protocol.RoleID{}) {
		t.Fatal("roleless child inherited the parent", id)
	}
	inv.Session.Delegation = nil
	inv.Turn.Roles.Team = nil
	inv.ProjectTask = &protocol.ProjectTaskWork{Role: &protocol.RoleReference{ID: worker, Revision: 4}}
	inv.Turn.Roles.Profiles = []protocol.RoleProfile{{ID: worker, Revision: 4}}
	if id := inv.ExecutingBot(); id != worker {
		t.Fatal("project task did not use its assigned role", id)
	}
	inv.ProjectTask = nil
	inv.Session.Association = &protocol.ConversationAssociation{Namespace: "fixture", Kind: protocol.GroupChatAssociationKind, ID: "room"}
	inv.Run.Kind = protocol.ConversationRunKindTask
	inv.Turn.Roles.Profiles[0].Name = "Reviewer"
	inv.Turn.Roles.ReplySpeaker = "Reviewer"
	inv.Message.References = []protocol.ConversationReference{{Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: worker, Revision: 4}}}}
	if id := inv.ExecutingBot(); id != worker {
		t.Fatal("discussion did not use the addressed speaker", id)
	}
	inv.Message.References = nil
	if id := inv.ExecutingBot(); id != (protocol.RoleID{}) {
		t.Fatal("unaddressed group inherited a selected role", id)
	}
}
