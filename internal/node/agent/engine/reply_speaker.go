package engine

import (
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func groupChatReplyRole(inv *store.AgentInvocation) *protocol.RoleProfile {
	if (!inv.Session.Association.IsGroupChat() && !store.IsTeamBotDiscussion(inv.Session)) || inv.Run.Kind != protocol.ConversationRunKindTask {
		return nil
	}
	selected := selectedRole(inv.Message)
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

func discussionRole(inv *store.AgentInvocation) (*protocol.RoleProfile, bool) {
	if inv.Session.Association.IsGroupChat() {
		return groupChatReplyRole(inv), true
	}
	if role := groupChatReplyRole(inv); role != nil {
		return role, true
	}
	return store.BotRecipientRoster(inv.Session.Association, inv.Turn.Roles)
}

func capturedReplySpeaker(inv *store.AgentInvocation) string {
	roles := inv.Turn.Roles
	if roles.ReplySpeaker == "" || inv.Run.Kind != protocol.ConversationRunKindTask {
		return ""
	}
	if inv.Session.Association.IsDirectoryDiscussion() {
		return roles.ReplySpeaker
	}
	if inv.Session.Delegation != nil {
		// The admitting Node marks only the actual child of a structured @role.
		return roles.ReplySpeaker
	}
	if groupChatReplyRole(inv) != nil {
		return roles.ReplySpeaker
	}
	if roles.Team == nil {
		return ""
	}
	// Guidance may borrow the running turn's capture, but it cannot become an
	// addressed turn without its own accepted team reference.
	for _, reference := range inv.Message.References {
		if reference.Target.Kind != "team" {
			continue
		}
		switch team := reference.Target.Data.(type) {
		case protocol.TeamReference:
			if team == *roles.Team {
				return roles.ReplySpeaker
			}
		case *protocol.TeamReference:
			if team != nil && *team == *roles.Team {
				return roles.ReplySpeaker
			}
		}
	}
	return ""
}
