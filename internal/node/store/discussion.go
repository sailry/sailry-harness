package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// DiscussionOnly retains the existing group policy and also covers native
// Bot conversations that are not group chats. It does not route recipients.
func DiscussionOnly(session protocol.Session) bool {
	if session.Association.IsSailryBotDiscussionFor(session.Config.Silent) {
		return session.IsSailryBotDiscussion()
	}
	return session.Association.IsGroupChat()
}

// IsDiscussionDocumentBinding distinguishes the native, current-session
// document path from workspace or package tools with the same operation.
func IsDiscussionDocumentBinding(binding *ApprovalBinding) bool {
	if binding == nil || !binding.DiscussionDocument || binding.Operation == nil ||
		binding.Owner != (protocol.PluginReference{}) || binding.ArtifactPackage == nil || binding.ArtifactPackage.Name == "" {
		return false
	}
	switch *binding.Operation {
	case protocol.ToolOperationListArtifacts, protocol.ToolOperationReadArtifact, protocol.ToolOperationWriteArtifact:
		return true
	default:
		return false
	}
}

// The saved session revision determines whether the turn has a plugin
// assistant. An old turn override or a mutable roster is not a scope change.
const discussionScopeColumns = `coalesce(a.namespace,''),coalesce(a.kind,''),coalesce(a.identity,''),coalesce(a.directory,''),a.group_members IS NOT NULL,a.channel IS NOT NULL,
	CASE WHEN a.namespace!='' AND a.namespace!='plugin' AND a.namespace NOT LIKE 'plugin:%' AND s.project IS NULL THEN
		coalesce(json_type(r.config,'$.assistant')!='null',0)=0
		AND NOT EXISTS(SELECT 1 FROM project_tasks pt WHERE pt.session=s.id)
		AND NOT EXISTS(
			SELECT 1 FROM agent_delegations d JOIN turns child ON child.id=d.turn WHERE child.session=s.id
		) ELSE 0 END,
	coalesce(json_extract(r.config,'$.silent'),0)!=0`

const discussionAssociationJoin = ` LEFT JOIN session_associations a ON a.session=s.id `

type discussionScope struct {
	association protocol.ConversationAssociation
	memberList  bool
	hasChannel  bool
	global      bool
	silent      bool
}

func (scope *discussionScope) scanTargets() []any {
	return []any{&scope.association.Namespace, &scope.association.Kind, &scope.association.ID, &scope.association.Directory, &scope.memberList, &scope.hasChannel, &scope.global, &scope.silent}
}

func (scope discussionScope) nativeBotAssociation() bool {
	// Identity checks only need to know whether a member list or channel was captured.
	if scope.memberList {
		scope.association.Members = &protocol.GroupChatMembers{}
	}
	if scope.hasChannel {
		scope.association.Channel = &protocol.ExternalRef{}
	}
	return scope.association.IsSailryBotDiscussionFor(scope.silent)
}

func (scope discussionScope) bot() bool {
	return scope.global && scope.nativeBotAssociation()
}

func (scope discussionScope) restricted() bool {
	if scope.nativeBotAssociation() {
		return scope.global
	}
	return scope.association.IsGroupChat()
}

// IsDiscussionSession checks the persisted scope before an operation executes.
func IsDiscussionSession(ctx context.Context, db *sql.Conn, session protocol.SessionID) (bool, error) {
	var scope discussionScope
	err := db.QueryRowContext(ctx, `SELECT `+discussionScopeColumns+`
		FROM sessions s JOIN session_revisions r ON r.session=s.id AND r.revision=s.revision`+discussionAssociationJoin+`WHERE s.id=?1`, session.String()).Scan(scope.scanTargets()...)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return scope.restricted(), err
}

func readDiscussionTurnScope(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (discussionScope, error) {
	var scope discussionScope
	err := db.QueryRowContext(ctx, `SELECT `+discussionScopeColumns+`
		FROM turns t JOIN sessions s ON s.id=t.session JOIN session_revisions r ON r.session=s.id AND r.revision=t.revision`+discussionAssociationJoin+`WHERE t.id=?1`, turn.String()).Scan(scope.scanTargets()...)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return scope, err
}

// IsDiscussionTurn uses the turn's saved revision, not the current draft.
func IsDiscussionTurn(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (bool, error) {
	scope, err := readDiscussionTurnScope(ctx, db, turn)
	return scope.restricted(), err
}

// IsRestrictedDiscussionTurn reports whether the turn belongs to a discussion
// that does not opt into full conversation tools (shell commands, plugins, etc.).
func IsRestrictedDiscussionTurn(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (bool, error) {
	scope, err := readDiscussionTurnScope(ctx, db, turn)
	if err != nil || !scope.restricted() {
		return false, err
	}
	return !FullConversationDiscussion(ctx, &scope.association), nil
}

func projectDiscussionSession(ctx context.Context, session *protocol.Session) {
	if !session.Archived && DiscussionOnly(*session) {
		if FullConversationDiscussion(ctx, session.Association) {
			session.Config = discussionConfigPreservePermission(session.Config)
		} else {
			session.Config = discussionConfig(session.Config)
		}
	}
}

// BotRecipientRoster resolves an associated standalone role, or checks the
// associated team's capture. A changed or incomplete roster cannot turn a
// restricted recipient into a more powerful default Bot.
func BotRecipientRoster(association *protocol.ConversationAssociation, roles protocol.RoleSnapshot) (*protocol.RoleProfile, bool) {
	return BotRecipientRosterFor(association, false, roles)
}

// BotRecipientRosterFor resolves a Bot recipient roster, including silent
// internal module discussions when silent is true.
func BotRecipientRosterFor(association *protocol.ConversationAssociation, silent bool, roles protocol.RoleSnapshot) (*protocol.RoleProfile, bool) {
	if !association.IsSailryBotDiscussionFor(silent) || association.IsGroupChat() || association.ID == "sailry" {
		return nil, true
	}
	if association.IsDirectoryDiscussion() {
		if roles.Execution != protocol.ConversationExecutionTeam {
			return nil, false
		}
		if association.Directory == DirectoryRole {
			if roles.Team == nil && len(roles.Profiles) == 1 && roles.Profiles[0].ID.String() == association.ID {
				return &roles.Profiles[0], true
			}
		} else if roles.Team != nil && roles.Team.ID.String() == association.ID {
			// A squad answers as itself, never as one of its members.
			return nil, true
		}
		return nil, false
	}
	if association.Kind == protocol.BotAssociationKind {
		// An owner-created Bot always answers on the model itself.
		return nil, roles.Execution == protocol.ConversationExecutionModel && roles.Team == nil && len(roles.Profiles) == 0
	}
	if association.Kind == protocol.ProjectLeadAssociationKind ||
		(!association.IsSailryBotDiscussion() && silent && association.IsSilentNativeDiscussion() &&
			!strings.HasPrefix(association.ID, "team:") && !strings.HasPrefix(association.ID, "role:")) {
		switch roles.Execution {
		case protocol.ConversationExecutionModel:
			return nil, roles.Team == nil && len(roles.Profiles) == 0
		case protocol.ConversationExecutionTeam:
			if roles.Team != nil {
				return nil, true
			}
			if len(roles.Profiles) == 1 {
				return &roles.Profiles[0], true
			}
			return nil, false
		default:
			return nil, false
		}
	}
	kind, id, _ := strings.Cut(association.ID, ":")
	if roles.Execution != protocol.ConversationExecutionTeam {
		return nil, false
	}
	if kind == "team" {
		return nil, roles.Team != nil && roles.Team.ID.String() == id
	}
	if roles.Team == nil && len(roles.Profiles) == 1 && roles.Profiles[0].ID.String() == id {
		return &roles.Profiles[0], true
	}
	return nil, false
}

// IsTeamBotDiscussion reports a projectless Sailry Bot discussion bound to a
// specific team (association ID "team:<id>" or a project lead with a captured
// team roster).
func IsTeamBotDiscussion(session protocol.Session) bool {
	return session.IsSailryBotDiscussion() && !session.Association.IsGroupChat() &&
		(strings.HasPrefix(session.Association.ID, "team:") || session.Association.Kind == protocol.ProjectLeadAssociationKind ||
			(!session.Association.IsSailryBotDiscussion() && session.Config.Silent && session.Association.IsSilentNativeDiscussion())) &&
		session.Roles.Team != nil
}

func botTurnConfig(config protocol.SessionConfig, association *protocol.ConversationAssociation, roles protocol.RoleSnapshot) protocol.SessionConfig {
	return botTurnConfigWith(discussionConfig(config), association, roles)
}

func botTurnConfigFull(config protocol.SessionConfig, association *protocol.ConversationAssociation, roles protocol.RoleSnapshot) protocol.SessionConfig {
	return botTurnConfigWith(discussionConfigPreservePermission(config), association, roles)
}

func botTurnConfigWith(config protocol.SessionConfig, association *protocol.ConversationAssociation, roles protocol.RoleSnapshot) protocol.SessionConfig {
	// The saved mode belongs to independent project execution, not to this turn.
	config.Mode = protocol.WorkModeCode
	role, _ := BotRecipientRosterFor(association, config.Silent, roles)
	if role == nil && roles.ReplySpeaker != "" {
		if association.IsGroupChat() && roles.Team == nil && len(roles.Profiles) == 1 && roles.ReplySpeaker == roles.Profiles[0].Name {
			role = &roles.Profiles[0]
		} else if association.IsSailryBotDiscussionFor(config.Silent) && !association.IsGroupChat() &&
			(strings.HasPrefix(association.ID, "team:") || association.Kind == protocol.ProjectLeadAssociationKind ||
				(!association.IsSailryBotDiscussion() && config.Silent && association.IsSilentNativeDiscussion())) && roles.Team != nil {
			for i := range roles.Profiles {
				if roles.Profiles[i].Name == roles.ReplySpeaker {
					role = &roles.Profiles[i]
					break
				}
			}
		}
	}
	if role != nil && role.ReadOnly && !association.IsDirectoryDiscussion() {
		config.Mode = protocol.WorkModePlan
	}
	return config
}
