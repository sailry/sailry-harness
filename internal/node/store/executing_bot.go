package store

import (
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ExecutingBot returns the captured identity of the actor performing this turn.
// A roster describes candidates. Only a selected actor owns private Bot data.
func (inv *AgentInvocation) ExecutingBot() protocol.RoleID {
	if step := inv.Turn.Roles.FlowStep; step != nil {
		return step.Role
	}
	if inv.Session.Delegation != nil {
		if inv.ChildRole != nil {
			return inv.ChildRole.ID
		}
		return protocol.RoleID{}
	}
	if role := inv.ProjectTaskRole(); role != nil {
		return role.ID
	}
	if DiscussionOnly(inv.Session) {
		if role, _ := inv.DiscussionRole(); role != nil {
			return role.ID
		}
		return protocol.RoleID{}
	}
	return inv.Turn.Roles.SelectedRole
}

func (inv *AgentInvocation) ProjectTaskRole() *protocol.RoleProfile {
	if step := inv.Turn.Roles.FlowStep; step != nil || inv.ProjectTask != nil && inv.ProjectTask.Team != nil && inv.Turn.Roles.Team != nil && inv.Turn.Roles.Lead != (protocol.RoleID{}) {
		id := inv.Turn.Roles.Lead
		if step != nil {
			id = step.Role
		}
		for i := range inv.Turn.Roles.Profiles {
			if inv.Turn.Roles.Profiles[i].ID == id {
				return &inv.Turn.Roles.Profiles[i]
			}
		}
	}
	if inv.ProjectTask == nil || inv.ProjectTask.Role == nil {
		return nil
	}
	for i := range inv.Turn.Roles.Profiles {
		role := &inv.Turn.Roles.Profiles[i]
		if role.ID == inv.ProjectTask.Role.ID && role.Revision == inv.ProjectTask.Role.Revision {
			return role
		}
	}
	return nil
}

func (inv *AgentInvocation) GroupChatReplyRole() *protocol.RoleProfile {
	if (!inv.Session.Association.IsGroupChat() && !IsTeamBotDiscussion(inv.Session)) || inv.Run.Kind != protocol.ConversationRunKindTask {
		return nil
	}
	selected := inv.AddressedRole()
	if selected != nil {
		for i := range inv.Turn.Roles.Profiles {
			role := &inv.Turn.Roles.Profiles[i]
			if role.ID == selected.ID && role.Revision == selected.Revision && role.Name == inv.Turn.Roles.ReplySpeaker {
				return role
			}
		}
	}
	return nil
}

func (inv *AgentInvocation) DiscussionRole() (*protocol.RoleProfile, bool) {
	if inv.Session.Association.IsGroupChat() {
		return inv.GroupChatReplyRole(), true
	}
	if role := inv.GroupChatReplyRole(); role != nil {
		return role, true
	}
	return BotRecipientRoster(inv.Session.Association, inv.Turn.Roles)
}

func (inv *AgentInvocation) AddressedRole() *protocol.RoleReference {
	for _, ref := range inv.Message.References {
		if ref.Target.Kind == "agent" {
			raw, _ := json.Marshal(ref.Target.Data)
			var role protocol.RoleReference
			if json.Unmarshal(raw, &role) == nil {
				return &role
			}
		}
	}
	return nil
}
