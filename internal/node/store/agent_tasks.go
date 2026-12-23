package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func startSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	draft := *request.Command.Data.(*protocol.ConversationStart)
	if err := validateAgentInput(draft.Message); err != nil {
		return protocol.Output{}, nil, commandFailed("session_prepare", err)
	}
	return startSessionDraft(ctx, db, node, profile, caller, request, draft, false)
}

func startSessionDraft(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request, draft protocol.ConversationStart, projectWork bool) (protocol.Output, []protocol.Event, error) {
	if err := checkConversationWritable(ctx, draft.Association); err != nil {
		return protocol.Output{}, nil, commandFailed("session_prepare", err)
	}
	if draft.UseExplicitConfig && request.Plugin != nil {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "the selected configuration requires a native controller")
	}
	if draft.Role != nil && request.Plugin != nil {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "role selection requires a native controller")
	}
	if err := validateModuleAgentInput(draft.Message); err != nil {
		return protocol.Output{}, nil, commandFailed("session_prepare", err)
	}
	if err := bindDirectoryDraft(ctx, db, &draft); err != nil {
		return protocol.Output{}, nil, commandFailed("session_prepare", err)
	}
	if request.Plugin != nil && (draft.Association.IsGroupChat() || draft.Project == nil && draft.Association.IsSailryBotDiscussionFor(draft.Silent)) {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "discussion associations require a native controller")
	}
	if err := prepareStartAssociation(&draft); err != nil {
		return protocol.Output{}, nil, commandFailed("session_prepare", err)
	}
	if draft.Association.IsDirectoryDiscussion() {
		if projectWork || request.Plugin != nil {
			return protocol.Output{}, nil, invalid("a contact discussion requires a native owner")
		}
		if _, err := prepareContactStart(ctx, db, &draft, false); err != nil {
			return protocol.Output{}, nil, commandFailed("session_prepare", err)
		}
	}
	if draft.Association != nil && draft.Association.Members != nil {
		if err := validateGroupChatMembers(ctx, db, *draft.Association.Members); err != nil {
			return protocol.Output{}, nil, commandFailed("session_prepare", err)
		}
	}
	roles, err := captureStartSessionRoles(ctx, db, node, draft)
	if err != nil {
		return protocol.Output{}, nil, commandFailed("session_roles", err)
	}
	var effective protocol.SessionConfig
	if projectWork {
		var sourceModel *protocol.RoleModel
		if input, ok := request.Command.Data.(*protocol.StartProjectTaskInput); ok {
			sourceModel = input.SourceModel
		}
		effective, err = startProjectWorkConfig(ctx, db, draft, roles, sourceModel)
	} else {
		effective, err = startSessionConfig(ctx, db, draft)
		if err == nil && draft.Association.IsGroupChat() && !draft.Association.IsSailryBotDiscussionFor(draft.Silent) {
			effective = discussionConfig(effective)
		}
	}
	if err != nil {
		return protocol.Output{}, nil, commandFailed("session_config", err)
	}
	if draft.Silent {
		effective.Silent = true
	}
	output, _, err := createSession(ctx, db, node, profile, protocol.CommandCreateSessionPayload{Project: draft.Project, Worktree: draft.Worktree, Config: &effective}, roles)
	if err != nil {
		return protocol.Output{}, nil, commandFailed("session_create", err)
	}
	session := output.Data.(protocol.Session)
	var archivedEvents []protocol.Event
	if draft.Association != nil {
		if err = insertSessionAssociation(ctx, db, session.ID, *draft.Association); err != nil {
			return protocol.Output{}, nil, commandFailed("session_association", err)
		}
		session.Association = draft.Association
		if draft.Association.IsDirectoryDiscussion() {
			archivedEvents, err = archivePreviousDirectorySessions(ctx, db, draft.Association, session.ID)
			if err != nil {
				return protocol.Output{}, nil, commandFailed("session_association", err)
			}
		}
	}
	if draft.Title != "" || request.Plugin != nil {
		output, _, err = renameSession(ctx, db, protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: draft.Title})
		if err != nil {
			return protocol.Output{}, nil, commandFailed("session_rename", err)
		}
		session = output.Data.(protocol.Session)
	}
	if request.Plugin == nil {
		if err = adoptDraftAttachments(ctx, db, caller, session.Worktree, draft.Message.Attachments); err != nil {
			return protocol.Output{}, nil, commandFailed("session_attachments", err)
		}
	}
	turn, err := insertTaskReplies(ctx, db, node, caller, request, session, draft.Message, true)
	if err != nil {
		return protocol.Output{}, nil, commandFailed("session_queue", err)
	}
	session, err = ReadSession(ctx, db, session.ID)
	if err != nil {
		return protocol.Output{}, nil, commandFailed("session_read", err)
	}
	return protocol.Output{Kind: "queued_turn", Data: turn}, append(archivedEvents, protocol.Event{Kind: "task_started", Data: protocol.EventTaskStartedPayload{Session: &session, Turn: turn}}), nil
}

func captureStartSessionRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, draft protocol.ConversationStart) (protocol.RoleSnapshot, error) {
	if draft.Role != nil {
		if draft.Execution != protocol.ConversationExecutionTeam || draft.Team != nil {
			return protocol.RoleSnapshot{}, invalid("role selection requires team execution without a selected team")
		}
		for id := range draft.Models {
			if id != draft.Role.ID {
				return protocol.RoleSnapshot{}, invalid("member model requires a role in the session roster")
			}
		}
		initial := protocol.DefaultRoleSnapshot()
		initial.Models = draft.Models
		roles, err := SelectSessionRoles(ctx, db, node, initial, []protocol.RoleReference{*draft.Role})
		roles.SelectedRole = draft.Role.ID
		return roles, err
	}
	if draft.Association.IsDirectoryDiscussion() && draft.Association.Directory == DirectoryTeam && draft.Team != nil {
		teamProfile, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", draft.Team.ID.String())
		if err != nil {
			return protocol.RoleSnapshot{}, err
		}
		if teamProfile != nil && teamProfile.Lead != nil {
			speakerID := *teamProfile.Lead
			if filtered, filterErr := contactMessage(ctx, db, draft.Association, draft.Message); filterErr == nil {
				if recipient, recErr := readInputRecipient(filtered); recErr == nil && recipient.role.Revision != 0 && slices.Contains(teamProfile.Members, recipient.role.ID) {
					speakerID = recipient.role.ID
				}
			}
			return CaptureGroupSpeakerRoles(ctx, db, node, draft.Team, teamProfile.MemberModels, speakerID)
		}
	}
	return CaptureSessionRoles(ctx, db, node, draft.Execution, draft.Team, draft.Models)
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
	var followUp *protocol.ProjectTaskWork
	var fingerprint [sha256.Size]byte
	if input.ExpectedDeliveryRevision != nil {
		if caller != node {
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "routed corrections require isolated admission")
		}
		user, err := CurrentUser(ctx, db)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		work, err := readProjectTaskWorkForSession(ctx, db, user.ID, session.ID)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if work == nil {
			return protocol.Output{}, nil, projectTaskDenied()
		}
		body, err := encode(input)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		fingerprint = sha256.Sum256(body)
		var previous []byte
		var turn protocol.TurnID
		var storedID string
		err = db.QueryRowContext(ctx, `SELECT fingerprint,turn FROM project_task_followups WHERE task=? AND revision=?`, work.ID.String(), *input.ExpectedDeliveryRevision).Scan(&previous, &storedID)
		switch {
		case err == nil:
			if !bytes.Equal(previous, fingerprint[:]) {
				return protocol.Output{}, nil, fault(protocol.ErrorCodeRevisionConflict, "a different follow-up already used this delivery")
			}
			if turn, err = protocol.ParseTurnID(storedID); err != nil {
				return protocol.Output{}, nil, err
			}
			queued, err := readTurnCapture(ctx, db, turn)
			return protocol.Output{Kind: "queued_turn", Data: queued}, nil, err
		case !errors.Is(err, sql.ErrNoRows):
			return protocol.Output{}, nil, err
		}
		if work.State != protocol.ProjectTaskWorkSubmitted || work.Revision != *input.ExpectedDeliveryRevision {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeRevisionConflict, "the project task delivery has changed")
		}
		followUp = work
	}
	if input.ExpectedRevision != nil {
		if err = checkRevision(session.Revision, *input.ExpectedRevision); err != nil {
			return protocol.Output{}, nil, err
		}
	}
	if err = validateAgentInput(input.Message); err != nil {
		return protocol.Output{}, nil, err
	}
	out, events, err := submitTaskMessage(ctx, db, node, caller, request, session, input.Message, true)
	if err == nil && followUp != nil {
		turn := out.Data.(protocol.QueuedTurn)
		_, err = db.ExecContext(ctx, `INSERT INTO project_task_followups(task,revision,fingerprint,turn) VALUES(?,?,?,?)`, followUp.ID.String(), *input.ExpectedDeliveryRevision, fingerprint[:], turn.ID.String())
	}
	return out, events, err
}

func submitTaskMessage(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request, session protocol.Session, message protocol.ConversationInput, ready bool) (protocol.Output, []protocol.Event, error) {
	var events []protocol.Event
	if request.Plugin == nil && message.ExternalSender == nil && session.Association.IsDirectoryDiscussion() {
		var err error
		events, err = resumeContactOnSend(ctx, db, &session)
		if err != nil {
			return protocol.Output{}, nil, err
		}
	}
	turn, err := insertTaskReplies(ctx, db, node, caller, request, session, message, ready)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	activity, err := readActivity(ctx, db, session.ID)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	events = append(events, protocol.Event{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: turn}})
	return protocol.Output{Kind: "queued_turn", Data: turn}, events, nil
}

// All speakers' captures, attachments and ordered queue entries are admitted
// in the same request transaction. Retrying it reuses the original result.
func insertTaskReplies(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request, session protocol.Session, message protocol.ConversationInput, ready bool) (protocol.QueuedTurn, error) {
	var first protocol.QueuedTurn
	inputs, ownerIndex, err := contactReplyInputs(ctx, db, session.Association, message)
	if err != nil {
		return first, err
	}
	for i, input := range inputs {
		settings, err := captureTaskSettings(ctx, db, node, request, session, input)
		if err != nil {
			return first, err
		}
		if len(inputs) > 1 {
			settings.turn.Roles.GroupReplyTo = &first.ID
			settings.turn.Roles.GroupObserver = i != ownerIndex
		}
		turn, err := insertAgentTurn(ctx, db, caller, request, session, settings, ready)
		if err != nil {
			return first, err
		}
		if err = bindAgentAttachments(ctx, db, turn.ID, session.Worktree, message.Attachments); err != nil {
			return first, err
		}
		if i == 0 {
			first = turn
		}
	}
	return first, nil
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
