package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func startSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	draft := *request.Command.Data.(*protocol.ConversationStart)
	if err := validateAgentInput(draft.Message); err != nil {
		return protocol.Output{}, nil, err
	}
	return startSessionDraft(ctx, db, node, profile, caller, request, draft, false)
}

func startSessionDraft(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request, draft protocol.ConversationStart, projectWork bool) (protocol.Output, []protocol.Event, error) {
	if err := checkConversationWritable(ctx, draft.Association); err != nil {
		return protocol.Output{}, nil, err
	}
	if draft.UseExplicitConfig && request.Plugin != nil {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "the selected configuration requires a native controller")
	}
	if draft.Role != nil && request.Plugin != nil {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "role selection requires a native controller")
	}
	if err := validateModuleAgentInput(draft.Message); err != nil {
		return protocol.Output{}, nil, err
	}
	if err := bindDirectoryDraft(ctx, db, &draft); err != nil {
		return protocol.Output{}, nil, err
	}
	if request.Plugin != nil && (draft.Association.IsGroupChat() || draft.Project == nil && draft.Association.IsSailryBotDiscussion()) {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "discussion associations require a native controller")
	}
	if err := prepareStartAssociation(&draft); err != nil {
		return protocol.Output{}, nil, err
	}
	if draft.Association.IsDirectoryDiscussion() {
		if projectWork || request.Plugin != nil {
			return protocol.Output{}, nil, invalid("a contact discussion requires a native owner")
		}
		existing, err := prepareContactStart(ctx, db, &draft)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if existing != (protocol.SessionID{}) {
			s, err := ReadSession(ctx, db, existing)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			if err = adoptDraftAttachments(ctx, db, caller, s.Worktree, draft.Message.Attachments); err != nil {
				return protocol.Output{}, nil, err
			}
			return submitTaskMessage(ctx, db, node, caller, request, s, draft.Message)
		}
	}
	if draft.Association != nil && draft.Association.Members != nil {
		if err := validateGroupChatMembers(ctx, db, *draft.Association.Members); err != nil {
			return protocol.Output{}, nil, err
		}
	}
	var roles protocol.RoleSnapshot
	var err error
	if draft.Role != nil {
		if draft.Execution != protocol.ConversationExecutionTeam || draft.Team != nil {
			return protocol.Output{}, nil, invalid("role selection requires team execution without a selected team")
		}
		for id := range draft.Models {
			if id != draft.Role.ID {
				return protocol.Output{}, nil, invalid("member model requires a role in the session roster")
			}
		}
		initial := protocol.DefaultRoleSnapshot()
		initial.Models = draft.Models
		roles, err = SelectSessionRoles(ctx, db, node, initial, []protocol.RoleReference{*draft.Role})
		roles.SelectedRole = draft.Role.ID
	} else if draft.Association.IsDirectoryDiscussion() && draft.Association.Directory == DirectoryTeam && draft.Team != nil {
		teamProfile, teamErr := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", draft.Team.ID.String())
		if teamErr != nil {
			return protocol.Output{}, nil, teamErr
		}
		if teamProfile != nil && teamProfile.Lead != nil {
			speakerID := *teamProfile.Lead
			if filtered, filterErr := contactMessage(ctx, db, draft.Association, draft.Message); filterErr == nil {
				if recipient, recErr := readInputRecipient(filtered); recErr == nil && recipient.role.Revision != 0 && slices.Contains(teamProfile.Members, recipient.role.ID) {
					speakerID = recipient.role.ID
				}
			}
			roles, err = CaptureGroupSpeakerRoles(ctx, db, node, draft.Team, teamProfile.MemberModels, speakerID)
		} else {
			roles, err = CaptureSessionRoles(ctx, db, node, draft.Execution, draft.Team, draft.Models)
		}
	} else {
		roles, err = CaptureSessionRoles(ctx, db, node, draft.Execution, draft.Team, draft.Models)
	}
	if err != nil {
		return protocol.Output{}, nil, err
	}
	var effective protocol.SessionConfig
	if projectWork {
		effective, err = startProjectWorkConfig(ctx, db, draft, roles)
	} else {
		effective, err = startSessionConfig(ctx, db, draft)
		if err == nil && draft.Association.IsGroupChat() && !draft.Association.IsSailryBotDiscussion() {
			effective = discussionConfig(effective)
		}
	}
	if err != nil {
		return protocol.Output{}, nil, err
	}
	output, _, err := createSession(ctx, db, node, profile, protocol.CommandCreateSessionPayload{Project: draft.Project, Worktree: draft.Worktree, Config: &effective}, roles)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	session := output.Data.(protocol.Session)
	if draft.Association != nil {
		if err = insertSessionAssociation(ctx, db, session.ID, *draft.Association); err != nil {
			return protocol.Output{}, nil, err
		}
		session.Association = draft.Association
	}
	if draft.Title != "" || request.Plugin != nil {
		output, _, err = renameSession(ctx, db, protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: draft.Title})
		if err != nil {
			return protocol.Output{}, nil, err
		}
		session = output.Data.(protocol.Session)
	}
	if request.Plugin == nil {
		if err = adoptDraftAttachments(ctx, db, caller, session.Worktree, draft.Message.Attachments); err != nil {
			return protocol.Output{}, nil, err
		}
	}
	settings, err := captureTaskSettings(ctx, db, node, request, session, draft.Message)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	turn, err := insertAgentTurn(ctx, db, caller, request, session, settings, true)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if err = bindAgentAttachments(ctx, db, turn.ID, session.Worktree, draft.Message.Attachments); err != nil {
		return protocol.Output{}, nil, err
	}
	session, err = ReadSession(ctx, db, session.ID)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	return protocol.Output{Kind: "queued_turn", Data: turn}, []protocol.Event{{Kind: "task_started", Data: protocol.EventTaskStartedPayload{Session: &session, Turn: turn}}}, nil
}

func submitTask(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	if request.Plugin != nil {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "task submission requires a native controller")
	}
	input := request.Command.Data.(*protocol.CommandSubmitTaskPayload)
	session, err := ReadSession(ctx, db, input.Session)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if input.ExpectedRevision != nil {
		if err = checkRevision(session.Revision, *input.ExpectedRevision); err != nil {
			return protocol.Output{}, nil, err
		}
	}
	if err = validateAgentInput(input.Message); err != nil {
		return protocol.Output{}, nil, err
	}
	return submitTaskMessage(ctx, db, node, caller, request, session, input.Message)
}

func submitTaskMessage(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request, session protocol.Session, message protocol.ConversationInput) (protocol.Output, []protocol.Event, error) {
	settings, err := captureTaskSettings(ctx, db, node, request, session, message)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	turn, err := insertAgentTurn(ctx, db, caller, request, session, settings, true)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if err = bindAgentAttachments(ctx, db, turn.ID, session.Worktree, message.Attachments); err != nil {
		return protocol.Output{}, nil, err
	}
	activity, err := readActivity(ctx, db, session.ID)
	return protocol.Output{Kind: "queued_turn", Data: turn}, []protocol.Event{{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: turn}}}, err
}

func validateSessionAssociation(association protocol.ConversationAssociation) error {
	label := func(value string) bool {
		if value == "" || len(value) > 64 {
			return false
		}
		for _, character := range value {
			if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || character == '-' || character == '_' || character == '.' {
				continue
			}
			return false
		}
		return true
	}
	if !label(association.Namespace) || !label(association.Kind) || strings.TrimSpace(association.ID) == "" || len(association.ID) > 256 || strings.TrimSpace(association.ID) != association.ID || strings.ContainsFunc(association.ID, unicode.IsControl) {
		return invalid("session association is invalid")
	}
	if association.Members != nil && association.Kind != protocol.NamedGroupChatAssociationKind {
		return invalid("only a named group chat association can have members")
	}
	if association.Channel != nil {
		if err := association.Channel.Validate(); err != nil {
			return invalid(err.Error())
		}
	}
	return nil
}
