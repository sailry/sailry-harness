package store

import "github.com/sailry/sailry-harness/internal/protocol"

// ExecutingBot returns the captured identity of the actor performing this turn.
// A roster describes candidates. Only a selected actor owns private Bot data.
func (inv *AgentInvocation) ExecutingBot() protocol.RoleID {
	if inv.Session.Delegation != nil {
		if inv.ChildRole != nil {
			return inv.ChildRole.ID
		}
		return protocol.RoleID{}
	}
	if inv.ProjectTask != nil && inv.ProjectTask.Role != nil {
		if role := inv.ProjectTaskRole(); role != nil {
			return role.ID
		}
		return protocol.RoleID{}
	}
	if DiscussionOnly(inv.Session) {
		if role, _ := inv.DiscussionRole(); role != nil {
			return role.ID
		}
		return protocol.RoleID{}
	}
	if inv.Turn.Roles.Team != nil {
		return protocol.RoleID{}
	}
	return inv.Turn.Roles.SelectedRole
}

func (inv *AgentInvocation) ProjectTaskRole() *protocol.RoleProfile {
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
	recipient, err := readInputRecipient(inv.Message)
	if err != nil || recipient.role.Revision == 0 {
		return nil
	}
	return &recipient.role
}
