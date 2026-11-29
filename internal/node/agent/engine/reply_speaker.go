package engine

import (
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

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
	if inv.GroupChatReplyRole() != nil {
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

func capturedReplySpeakerRole(inv *store.AgentInvocation) *protocol.RoleID {
	if capturedReplySpeaker(inv) == "" {
		return nil
	}
	if id := inv.ExecutingBot(); id != (protocol.RoleID{}) {
		return &id
	}
	return nil
}
