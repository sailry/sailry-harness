package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// GroupChatOperation is the native scoped operation allowlist for discussion.
func GroupChatOperation(operation protocol.ToolOperation) bool {
	return operation == protocol.ToolOperationStartProjectTask || operation == protocol.ToolOperationReadProjectTask ||
		operation == protocol.ToolOperationCreateProjectTodo || operation == protocol.ToolOperationAssignProjectTaskOwner
}

func discussionConfig(config protocol.SessionConfig) protocol.SessionConfig {
	config.Permission = protocol.PermissionAsk
	// Historic settings remain intact, but a discussion does not bind a
	// plugin assistant, mode options, or a connection as its execution scope.
	config.Assistant, config.Resource = nil, nil
	config.Options = map[string]map[string]json.RawMessage{}
	return config
}

func discussionConfigPreservePermission(config protocol.SessionConfig) protocol.SessionConfig {
	switch config.Permission {
	case protocol.PermissionAsk, protocol.PermissionSmart, protocol.PermissionFull:
	case protocol.PermissionProject:
		config.Permission = protocol.PermissionSmart
	default:
		config.Permission = protocol.PermissionAsk
	}
	config.Assistant, config.Resource = nil, nil
	config.Options = map[string]map[string]json.RawMessage{}
	return config
}

func prepareStartAssociation(draft *protocol.ConversationStart) error {
	association := draft.Association
	if association == nil {
		return nil
	}
	if err := validateSessionAssociation(*association); err != nil {
		return err
	}
	if association.Kind != protocol.NamedGroupChatAssociationKind {
		return nil
	}
	if association.Members == nil {
		return invalid("named group chat requires a member list")
	}
	if draft.Project != nil || draft.Worktree != nil || draft.Team != nil || draft.Role != nil || len(draft.Models) != 0 {
		return invalid("named group chat cannot select a project, worktree, team or role as its execution scope")
	}
	if draft.Execution != protocol.ConversationExecutionModel && draft.Execution != protocol.ConversationExecutionTeam {
		return invalid("invalid execution selection")
	}
	// The protocol defaults to team execution if omitted. A member list is
	// not a default execution roster: only an addressed turn captures one.
	draft.Execution = protocol.ConversationExecutionModel
	return nil
}

func validateGroupChatMembers(ctx context.Context, db *sql.Conn, members protocol.GroupChatMembers) error {
	teams := make(map[protocol.TeamID]bool, len(members.Teams))
	for _, id := range members.Teams {
		if id == (protocol.TeamID{}) || teams[id] {
			return invalid("group chat requires distinct team IDs")
		}
		teams[id] = true
		if _, err := readSelectedTeam(ctx, db, protocol.TeamSelection{ID: id}); err != nil {
			return err
		}
	}
	roles := make(map[protocol.RoleID]bool, len(members.Roles))
	for _, id := range members.Roles {
		if id == (protocol.RoleID{}) || roles[id] {
			return invalid("group chat requires distinct role IDs")
		}
		roles[id] = true
		role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", id.String())
		if err != nil {
			return err
		}
		if role == nil {
			return fault(protocol.ErrorCodeNotFound, "role does not exist")
		}
	}
	return nil
}

func checkGroupChatRecipient(session protocol.Session, recipient inputRecipient) error {
	association := session.Association
	if association == nil || association.Kind != protocol.NamedGroupChatAssociationKind {
		return nil
	}
	// A record written by an older Node without its roster is not an open group.
	if association.Members == nil {
		return fault(protocol.ErrorCodePermissionDenied, "named group chat is missing its member list")
	}
	if recipient.team.Revision != 0 && !association.Members.AllowsTeam(recipient.team.ID) ||
		recipient.role.Revision != 0 && !association.Members.AllowsRole(recipient.role.ID) {
		return fault(protocol.ErrorCodePermissionDenied, "recipient is not a member of this group chat")
	}
	return nil
}

func insertSessionAssociation(ctx context.Context, db *sql.Conn, session protocol.SessionID, association protocol.ConversationAssociation) error {
	var members, channel any
	if association.Members != nil {
		body, err := encode(association.Members)
		if err != nil {
			return err
		}
		members = body
	}
	if association.Channel != nil {
		body, err := encode(association.Channel)
		if err != nil {
			return err
		}
		channel = body
	}
	_, err := db.ExecContext(ctx, "INSERT INTO session_associations(session,namespace,kind,identity,group_members,channel,directory) VALUES(?1,?2,?3,?4,?5,?6,?7)",
		session.String(), association.Namespace, association.Kind, association.ID, members, channel, association.Directory)
	return err
}

func decodeSessionAssociationBlobs(association *protocol.ConversationAssociation, members, channel []byte) error {
	if members != nil {
		association.Members = new(protocol.GroupChatMembers)
		if err := json.Unmarshal(members, association.Members); err != nil {
			return err
		}
	}
	if channel != nil {
		association.Channel = new(protocol.ExternalRef)
		if err := json.Unmarshal(channel, association.Channel); err != nil {
			return err
		}
	}
	return nil
}
