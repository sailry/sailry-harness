package store

import (
	"context"
	"database/sql"
	"math"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const frozenRoleRecipientMessage = "select one role from the frozen session roster"

type inputRecipient struct {
	team protocol.TeamReference
	role protocol.RoleReference
}

func (recipient inputRecipient) teamSelection() *protocol.TeamSelection {
	if recipient.team.Revision == 0 {
		return nil
	}
	return &protocol.TeamSelection{ID: recipient.team.ID, Revision: &recipient.team.Revision}
}

func readInputRecipient(input protocol.ConversationInput) (inputRecipient, error) {
	var recipient inputRecipient
	for _, reference := range input.References {
		kind := reference.Target.Kind
		if kind != "team" && kind != "agent" {
			continue
		}
		if recipient != (inputRecipient{}) {
			if kind == "agent" && recipient.role.Revision != 0 {
				return inputRecipient{}, invalid(frozenRoleRecipientMessage)
			}
			return inputRecipient{}, invalid("select at most one agent or team recipient")
		}
		if kind == "team" {
			team, ok := dispatchValue[protocol.TeamReference](reference.Target.Data)
			if !ok || team.ID == (protocol.TeamID{}) || team.Revision == 0 || team.Revision > math.MaxInt64 {
				return inputRecipient{}, invalid("team recipient requires a team ID and revision")
			}
			recipient.team = team
		} else {
			role, ok := dispatchValue[protocol.RoleReference](reference.Target.Data)
			if !ok || role.ID == (protocol.RoleID{}) || role.Revision == 0 || role.Revision > math.MaxInt64 {
				return inputRecipient{}, invalid("agent recipient requires a role ID and revision")
			}
			recipient.role = role
		}
	}
	return recipient, nil
}

func nativeGroupChat(session protocol.Session) bool {
	return session.Association != nil && session.Association.Kind == protocol.GroupChatAssociationKind &&
		session.Project == nil && session.Delegation == nil && session.Config.Resource == nil && session.Config.Assistant == nil
}

func rejectAddressedGuidance(message protocol.ConversationInput) error {
	for _, reference := range message.References {
		if reference.Target.Kind == "team" || reference.Target.Kind == "agent" {
			return fault(protocol.ErrorCodePermissionDenied, "an agent or team recipient requires a separate turn and cannot guide a running turn")
		}
	}
	return nil
}

// captureTaskSettings routes a group chat recipient on an independent turn.
// Neither the selected lead nor the scoped roster changes the session defaults.
func captureTaskSettings(ctx context.Context, db *sql.Conn, node protocol.NodeID, request protocol.Request, session protocol.Session, input protocol.ConversationInput) (turnSettings, error) {
	recipient, err := readInputRecipient(input)
	if err != nil {
		return turnSettings{}, err
	}
	group := nativeGroupChat(session)
	selection := recipient.teamSelection()
	addressed := recipient != (inputRecipient{})
	if (selection != nil && !group) || (group && addressed && request.Plugin != nil) {
		return turnSettings{}, fault(protocol.ErrorCodePermissionDenied, "team and group chat recipients require a native group chat controller")
	}
	if group && addressed && request.Command.Kind == "queue_turn" {
		active, err := hasRunningTurn(ctx, db, session.ID)
		if err != nil {
			return turnSettings{}, err
		}
		if active {
			return turnSettings{}, fault(protocol.ErrorCodeBusy, "addressed input cannot be enqueued from a running group chat")
		}
	}
	var team *protocol.TeamReference
	if selection != nil {
		team = &recipient.team
		if hasRemoteModelCapture(session, node) {
			return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
		}
		session.Roles, err = CaptureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, selection, nil)
		if err != nil {
			return turnSettings{}, err
		}
		session.Config, err = configureSessionTeam(ctx, db, session.Config, selection)
		if err != nil {
			return turnSettings{}, err
		}
		// The team lead selects a model from the local Node catalogue rather
		// than from a provider snapshot retained by the session.
		session.Profile = nil
	} else if group && recipient.role.Revision != 0 {
		session.Roles, err = SelectSessionRoles(ctx, db, node, protocol.DefaultRoleSnapshot(), []protocol.RoleReference{recipient.role})
		if err != nil {
			return turnSettings{}, err
		}
	}
	if err = validateAgentReferences(ctx, db, session, input, nil, team); err != nil {
		return turnSettings{}, err
	}
	settings, err := captureTurnSettings(ctx, db, node, session, protocol.ConversationRunKindTask)
	if err == nil && selection != nil {
		selected, teamErr := readSelectedTeam(ctx, db, *selection)
		if teamErr != nil {
			return turnSettings{}, teamErr
		}
		settings.turn.Roles.ReplySpeaker = selected.Name
		settings.configOverride, err = encode(settings.turn.Config)
	}
	return settings, err
}
