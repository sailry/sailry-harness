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

// GroupChatReplyRole returns the addressed or selected member role replying in
// a group chat, team Bot discussion, or coordinator-led group directory.
func (inv *AgentInvocation) GroupChatReplyRole() *protocol.RoleProfile {
	if inv.Run.Kind != protocol.ConversationRunKindTask {
		return nil
	}
	if inv.Session.Association.IsDirectoryDiscussion() && inv.Session.Association.Directory == DirectoryTeam {
		if inv.Turn.Roles.SelectedRole == (protocol.RoleID{}) {
			return nil
		}
		for i := range inv.Turn.Roles.Profiles {
			role := &inv.Turn.Roles.Profiles[i]
			if role.ID == inv.Turn.Roles.SelectedRole {
				return role
			}
		}
		return nil
	}
	if !inv.Session.Association.IsGroupChat() && !IsTeamBotDiscussion(inv.Session) {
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
	if inv.Session.Association.IsDirectoryDiscussion() && inv.Session.Association.Directory == DirectoryTeam && inv.Turn.Roles.SelectedRole != (protocol.RoleID{}) {
		return inv.GroupChatReplyRole(), true
	}
	if role := inv.GroupChatReplyRole(); role != nil {
		return role, true
	}
	return BotRecipientRosterFor(inv.Session.Association, inv.Session.Config.Silent, inv.Turn.Roles)
}

func (inv *AgentInvocation) AddressedRoles() []protocol.RoleReference {
	roles, err := readInputRoles(inv.Message)
	if err != nil {
		return nil
	}
	return roles
}

func (inv *AgentInvocation) AddressedRole() *protocol.RoleReference {
	roles := inv.AddressedRoles()
	if len(roles) == 0 {
		return nil
	}
	return &roles[0]
}
