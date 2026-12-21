package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func SupportsAgentCommand(kind string) bool {
	switch kind {
	case "resume_controller_login", "retry_child_turn", "start_project_task", "stop_project_task", "list_project_task_work", "list_standing_approvals", "create_standing_approval", "revoke_standing_approval":
		return true
	case "start_session", "submit_task", "set_session_roles", "set_session_team", "set_session_member_model", "create_session_at", "set_session_config", "submit_turn", "queue_turn", "guide_turn", "stop_turn", "start_queued_turn", "compact_context", "read_conversation", "read_conversation_runs", "read_conversation_run", "read_turn", "read_turn_capture", "read_tool_detail", "read_tool_output", "list_conversation_assets", "read_usage", "search_conversation", "fork_conversation", "fork_conversation_at", "move_conversation", "rewind_conversation", "replace_turn", "resolve_approval", "resolve_question", "read_queued_turn", "edit_queued_turn", "remove_queued_turn", "send_queued_turn", "guide_queued_turn", "withdraw_guidance", "move_queued_turn", "set_queue_paused", "read_compaction_settings", "save_compaction_settings":
		return true
	}
	return false
}
func ExecuteAgentCommand(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request, now time.Time) (protocol.Output, []protocol.Event, error) {
	switch request.Command.Kind {
	case "resume_controller_login":
		return resumeControllerLogin(ctx, db, node, caller, request, now)
	case "retry_child_turn":
		return RetryChildTurn(ctx, db, node, caller, request, request.Command.Data.(*protocol.CommandRetryChildTurnPayload).Turn, now)
	case "start_session":
		return startSession(ctx, db, node, profile, caller, request)
	case "start_project_task":
		return startBoardProjectTask(ctx, db, node, profile, caller, request, now)
	case "stop_project_task":
		return stopProjectTask(ctx, db, *request.Command.Data.(*protocol.StopProjectTaskInput), now)
	case "submit_task":
		return submitTask(ctx, db, node, caller, request)
	case "set_session_roles", "set_session_team", "set_session_member_model":
		return sessionTeamCommand(ctx, db, node, request.Command)
	case "create_session_at":
		v := request.Command.Data.(*protocol.CommandCreateSessionAtPayload)
		if v.Target != node {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeWrongTarget, "session target belongs to another Node")
		}
		if v.Config != nil && v.ProviderRevision > 0 {
			saved, err := readProviderConfiguration(ctx, db, v.Config.Provider)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			if saved == nil || saved.Provider == nil {
				return protocol.Output{}, nil, protocol.NewConfigurationFault(protocol.ConfigurationProviderMissing, "provider is unavailable")
			}
			if err = checkRevision(saved.Provider.Revision, v.ProviderRevision); err != nil {
				return protocol.Output{}, nil, err
			}
		}
		return createSession(ctx, db, node, profile, protocol.CommandCreateSessionPayload{Project: v.Project, Worktree: v.Worktree, Config: v.Config})
	case "set_session_config":
		v := request.Command.Data.(*protocol.CommandSetSessionConfigPayload)
		session, err := checkedSession(ctx, db, v.Session, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if hasRemoteModelCapture(session, node) {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotConfigured, "legacy remote model sessions cannot be reassigned; create a new session on this Node")
		}
		if DiscussionOnly(session) {
			if FullConversationDiscussion(ctx, session.Association) {
				switch v.Config.Permission {
				case protocol.PermissionAsk, protocol.PermissionSmart, protocol.PermissionFull:
				default:
					return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "discussion permission must be ask, smart, or full")
				}
				if v.Config.Resource != nil || v.Config.Assistant != nil {
					return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "a discussion cannot bind an assistant or connection")
				}
				v = &protocol.CommandSetSessionConfigPayload{Session: v.Session, ExpectedRevision: v.ExpectedRevision, Config: discussionConfigPreservePermission(v.Config)}
			} else {
				if v.Config.Permission != protocol.PermissionAsk {
					return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "discussion permission is fixed to Ask")
				}
				if v.Config.Resource != nil || v.Config.Assistant != nil {
					return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "a discussion cannot bind an assistant or connection")
				}
				v = &protocol.CommandSetSessionConfigPayload{Session: v.Session, ExpectedRevision: v.ExpectedRevision, Config: discussionConfig(v.Config)}
			}
		}
		if err = validateConfig(ctx, db, node, v.Config); err != nil {
			return protocol.Output{}, nil, err
		}
		if !sameAssistant(session.Config.Resource, v.Config.Resource) || !sameAssistant(session.Config.Assistant, v.Config.Assistant) {
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "conversation resource and assistant scope are immutable")
		}
		session.Config = v.Config
		return reviseSession(ctx, db, session)
	case "submit_turn", "queue_turn":
		var id protocol.SessionID
		var revision uint64
		ready := true
		if request.Command.Kind == "submit_turn" {
			v := request.Command.Data.(*protocol.CommandSubmitTurnPayload)
			id, revision = v.Session, v.ExpectedRevision
		} else {
			v := request.Command.Data.(*protocol.CommandQueueTurnPayload)
			id, revision = v.Session, v.ExpectedRevision
			ready = v.AutoStart
		}
		// The event below reads activity once, after the queue has changed.
		session, err := checkedSessionDefinition(ctx, db, id, revision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if err := checkConversationWritable(ctx, session.Association); err != nil {
			return protocol.Output{}, nil, err
		}
		message, err := agentInput(request.Command)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if err = validateAgentInput(message); err != nil {
			return protocol.Output{}, nil, err
		}
		turn, err := insertTaskReplies(ctx, db, node, caller, request, session, message, ready)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		activity, err := readActivity(ctx, db, id)
		return protocol.Output{Kind: "queued_turn", Data: turn}, []protocol.Event{{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: turn}}}, err
	case "compact_context":
		v := request.Command.Data.(*protocol.CommandCompactContextPayload)
		session, err := checkedSession(ctx, db, v.Session, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if _, err = agentInput(request.Command); err != nil {
			return protocol.Output{}, nil, err
		}
		turn, err := admitAgentTurn(ctx, db, node, caller, request, session, protocol.ConversationRunKindCompaction, true)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		activity, err := readActivity(ctx, db, v.Session)
		return protocol.Output{Kind: "queued_turn", Data: turn}, []protocol.Event{{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: turn}}}, err
	case "guide_turn":
		v := request.Command.Data.(*protocol.CommandGuideTurnPayload)
		target, err := activeAgentRun(ctx, db, v.Recipient)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if isolatedTaskInput(target) {
			return protocol.Output{}, nil, new(guidanceScopeMismatch)
		}
		origin, err := readDelegation(ctx, db, target.Turn)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if origin != nil {
			return guideDelegatedTurn(ctx, db, caller, request, target, *v, now)
		}
		session, err := ReadSession(ctx, db, target.Session)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if err = validateAgentInput(v.Message); err != nil {
			return protocol.Output{}, nil, err
		}
		if err = rejectAddressedGuidance(v.Message); err != nil {
			return protocol.Output{}, nil, err
		}
		if session.Delegation != nil {
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
		}
		// Guidance joins the running turn, so it freezes every setting that
		// turn captured and ignores any composer config edits made since.
		// Guidance that ends up as its own turn is recaptured from the session
		// on release (releaseGuidance).
		settings, err := readTurnSettings(ctx, db, target.Turn)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		// The guidance has its own user input if its recipient ends before it can join.
		settings.turn.Roles.GroupReplyTo, settings.turn.Roles.GroupObserver = nil, false
		frozen := session
		frozen.Config, frozen.Roles = settings.turn.Config, settings.turn.Roles
		if err = validateAgentReferences(ctx, db, frozen, v.Message, settings.turn.Plugins, nil); err != nil {
			return protocol.Output{}, nil, err
		}
		turn, err := insertAgentTurn(ctx, db, caller, request, session, settings, true)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if err = bindAgentAttachments(ctx, db, turn.ID, session.Worktree, v.Message.Attachments); err != nil {
			return protocol.Output{}, nil, err
		}
		if err = tagGuidance(ctx, db, turn.ID, target.Turn); err != nil {
			return protocol.Output{}, nil, err
		}
		activity, err := readActivity(ctx, db, target.Session)
		return protocol.Output{Kind: "queued_turn", Data: turn}, []protocol.Event{{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: turn}}}, err
	case "stop_turn":
		turn := request.Command.Data.(*protocol.CommandStopTurnPayload).Turn
		// A late click on an already cancelled child is not evidence for how it ended.
		if _, err := db.ExecContext(ctx, `UPDATE agent_delegations SET stop_requested=1 WHERE turn=?1
			AND EXISTS (SELECT 1 FROM agent_runs WHERE turn=?1 AND json_extract(body,'$.status') IN ('queued','running','stopping'))`, turn.String()); err != nil {
			return protocol.Output{}, nil, err
		}
		run, err := interruptAgentTurn(ctx, db, turn, now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		events, err := stoppedTurnActivity(ctx, db, run, now)
		return protocol.Output{Kind: "run", Data: run}, events, err
	case "start_queued_turn":
		run, err := startQueued(ctx, db, request.Command.Data.(*protocol.CommandStartQueuedTurnPayload).Turn)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		events, err := activityEvent(ctx, db, run.Session)
		return protocol.Output{Kind: "run", Data: run}, events, err
	case "fork_conversation":
		value, events, err := forkConversation(ctx, db, *request.Command.Data.(*protocol.CommandForkConversationPayload))
		return protocol.Output{Kind: "session", Data: value}, events, err
	case "fork_conversation_at":
		return forkConversationAt(ctx, db, *request.Command.Data.(*protocol.CommandForkConversationAtPayload))
	case "move_conversation":
		return moveConversation(ctx, db, *request.Command.Data.(*protocol.CommandMoveConversationPayload))
	case "rewind_conversation":
		value, events, err := rewindConversation(ctx, db, *request.Command.Data.(*protocol.CommandRewindConversationPayload), true)
		return protocol.Output{Kind: "rewound", Data: value}, events, err
	case "replace_turn":
		return replaceConversationTurn(ctx, db, node, caller, request)
	case "resolve_approval":
		return resolveApproval(ctx, db, *request.Command.Data.(*protocol.CommandResolveApprovalPayload))
	case "create_standing_approval":
		draft, ok := protocol.DataAs[protocol.StandingApprovalDraft](request.Command.Data)
		if !ok {
			return protocol.Output{}, nil, invalid("invalid standing approval draft")
		}
		grant, events, err := CreateStandingApproval(ctx, db, draft, now)
		return protocol.Output{Kind: "standing_approval", Data: grant}, events, err
	case "revoke_standing_approval":
		v, ok := protocol.DataAs[protocol.CommandRevokeStandingApprovalPayload](request.Command.Data)
		if !ok {
			return protocol.Output{}, nil, invalid("invalid standing approval revoke payload")
		}
		grant, events, err := RevokeStandingApproval(ctx, db, v.ID, v.ExpectedRevision, now)
		return protocol.Output{Kind: "standing_approval", Data: grant}, events, err
	case "resolve_question":
		return resolveQuestion(ctx, db, node, caller, request)
	case "save_compaction_settings":
		return saveCompaction(ctx, db, *request.Command.Data.(*protocol.ConversationCompactionSettings))
	case "edit_queued_turn", "remove_queued_turn", "send_queued_turn", "guide_queued_turn", "withdraw_guidance", "move_queued_turn", "set_queue_paused":
		return executeQueueCommand(ctx, db, caller, request, now)
	default:
		output, err := ReadAgentCommand(ctx, db, node, request.Command)
		return output, nil, err
	}
}
func sameAssistant(a, b any) bool {
	x, _ := encode(a)
	y, _ := encode(b)
	return string(x) == string(y)
}
func bindAgentAttachments(ctx context.Context, db *sql.Conn, turn protocol.TurnID, worktree protocol.WorktreeID, ids []protocol.AttachmentID) error {
	if _, err := db.ExecContext(ctx, "DELETE FROM turn_attachments WHERE turn=?1", turn.String()); err != nil {
		return err
	}
	for i, id := range ids {
		var bound bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM attachments WHERE id=?1 AND worktree=?2)", id.String(), worktree.String()).Scan(&bound); err != nil {
			return err
		}
		if !bound {
			return attachmentMissing(id)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO turn_attachments(turn,attachment,position) VALUES(?1,?2,?3)", turn.String(), id.String(), i); err != nil {
			return err
		}
	}
	return nil
}
func executeQueueCommand(ctx context.Context, db *sql.Conn, caller protocol.NodeID, request protocol.Request, now time.Time) (protocol.Output, []protocol.Event, error) {
	var session protocol.SessionID
	changed := []protocol.ConversationRun{}
	switch v := request.Command.Data.(type) {
	case *protocol.CommandEditQueuedTurnPayload:
		run, err := checkQueueItem(ctx, db, v.Turn, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if isolatedTaskInput(run) {
			return protocol.Output{}, nil, new(queueInputNotEditable)
		}
		if err = validateAgentInput(v.Message); err != nil {
			return protocol.Output{}, nil, err
		}
		if run.Status != protocol.ConversationStatusQueued {
			retained, err := retainedTurn(ctx, db, v.Turn)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			if !retained {
				return protocol.Output{}, nil, new(queueInputNotEditable)
			}
		}
		if err = recaptureDetachedGuidance(ctx, db, v.Turn); err != nil {
			return protocol.Output{}, nil, err
		}
		queued, err := readQueuedMessage(ctx, db, v.Turn)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		owner, err := ReadSession(ctx, db, queued.Turn.Session)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		turns := []protocol.TurnID{v.Turn}
		if group := queued.Turn.Roles.GroupReplyTo; group != nil {
			if *group != v.Turn || request.Plugin != nil {
				return protocol.Output{}, nil, new(queueInputNotEditable)
			}
			turns, err = pendingTurns(ctx, db, queuedInputTurnsSQL, v.Turn.String())
			if err != nil {
				return protocol.Output{}, nil, err
			}
			inputs, _, err := contactReplyInputs(ctx, db, owner.Association, v.Message)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			if len(inputs) != len(turns) {
				return protocol.Output{}, nil, invalid("queued input cannot change its group chat recipients")
			}
			for i, id := range turns {
				capture, err := readTurnCapture(ctx, db, id)
				if err != nil {
					return protocol.Output{}, nil, err
				}
				member, err := readInputRecipient(inputs[i])
				if err != nil || member.role.ID != capture.Roles.SelectedRole {
					return protocol.Output{}, nil, invalid("queued input cannot change its group chat recipients")
				}
				owner.Config, owner.Roles = capture.Config, capture.Roles
				if err := validateAgentReferences(ctx, db, owner, inputs[i], capture.Plugins, nil); err != nil {
					return protocol.Output{}, nil, err
				}
			}
		} else if err = validateQueuedEdit(ctx, db, owner, queued, v.Message, request.Plugin != nil); err != nil {
			return protocol.Output{}, nil, err
		}
		if run.Guidance != nil {
			if err = rejectAddressedGuidance(v.Message); err != nil {
				return protocol.Output{}, nil, err
			}
		}
		if run.Notice || run.Kind != protocol.ConversationRunKindTask {
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "queued maintenance input is read-only")
		}
		message, err := encode(v.Message)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		for _, id := range turns {
			if err = bindAgentAttachments(ctx, db, id, run.Worktree, v.Message.Attachments); err != nil {
				return protocol.Output{}, nil, err
			}
			// Retained inputs already have a run copy; other turns read the edited request ledger.
			if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET input=?2 WHERE turn=?1 AND input IS NOT NULL", id.String(), message); err != nil {
				return protocol.Output{}, nil, err
			}
			if _, err = db.ExecContext(ctx, "UPDATE agent_pending SET revision=revision+1,request=?2,caller=?3,recipient=NULL WHERE turn=?1", id.String(), request.ID.String(), caller[:]); err != nil {
				return protocol.Output{}, nil, err
			}
		}
		session = run.Session
		run.Revision = queued.Turn.Revision
		changed = append(changed, run)
		if err = bumpQueue(ctx, db, session); err != nil {
			return protocol.Output{}, nil, err
		}
	case *protocol.CommandRemoveQueuedTurnPayload:
		run, err := checkQueueItem(ctx, db, v.Turn, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		run, err = stopAgentTurn(ctx, db, v.Turn, now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		session = run.Session
		changed = append(changed, run)
	case *protocol.CommandSendQueuedTurnPayload:
		run, err := checkQueueItem(ctx, db, v.Turn, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		session = run.Session
		active, err := readBodies[protocol.ConversationRun](ctx, db, "SELECT a.body FROM agent_runs a JOIN turns t ON t.id=a.turn WHERE t.session=?1 AND json_extract(a.body,'$.status') IN ('running','stopping')", session.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		changed, err = sendQueuedNow(ctx, db, run, active, now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
	case *protocol.CommandGuideQueuedTurnPayload:
		run, err := checkQueueItem(ctx, db, v.Turn, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		changed, err = addressGuidance(ctx, db, v.Turn, v.Recipient, &now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		session = run.Session
		if len(changed) == 0 {
			run, err = ReadAgentRun(ctx, db, v.Turn)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			changed = append(changed, run)
		}
	case *protocol.CommandWithdrawGuidancePayload:
		run, err := checkQueueItem(ctx, db, v.Turn, v.ExpectedRevision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if err = recaptureDetachedGuidance(ctx, db, v.Turn); err != nil {
			return protocol.Output{}, nil, err
		}
		result, err := db.ExecContext(ctx, "UPDATE agent_pending SET recipient=NULL,revision=revision+1 WHERE turn=?1 AND recipient IS NOT NULL", v.Turn.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if n == 0 {
			return protocol.Output{}, nil, new(guidanceNotPending)
		}
		if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET ready=0 WHERE turn=?1", v.Turn.String()); err != nil {
			return protocol.Output{}, nil, err
		}
		session = run.Session
		if err = bumpQueue(ctx, db, session); err != nil {
			return protocol.Output{}, nil, err
		}
		run, err = ReadAgentRun(ctx, db, v.Turn)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		changed = append(changed, run)
	case *protocol.CommandMoveQueuedTurnPayload:
		session = v.Session
		queue, err := ReadQueue(ctx, db, session)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if queue.Revision != v.ExpectedRevision {
			return protocol.Output{}, nil, new(queueRevisionChanged)
		}
		if err = reorderQueue(ctx, db, session, v.Turn, v.Before); err != nil {
			return protocol.Output{}, nil, err
		}
	case *protocol.CommandSetQueuePausedPayload:
		session = v.Session
		queue, err := ReadQueue(ctx, db, session)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if queue.Revision != v.ExpectedRevision {
			return protocol.Output{}, nil, new(queueRevisionChanged)
		}
		if v.Paused {
			err = pauseQueue(ctx, db, session, protocol.ConversationQueuePauseUser)
		} else {
			err = setQueuePaused(ctx, db, session, false)
		}
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if v.Paused {
			for _, item := range queue.Items {
				if item.Guidance != nil {
					if err = recaptureDetachedGuidance(ctx, db, item.Turn); err != nil {
						return protocol.Output{}, nil, err
					}
				}
			}
			if _, err = db.ExecContext(ctx, "UPDATE agent_pending SET recipient=NULL,revision=revision+1 WHERE turn IN (SELECT id FROM turns WHERE session=?1) AND recipient IS NOT NULL", session.String()); err != nil {
				return protocol.Output{}, nil, err
			}
		}
	default:
		return protocol.Output{}, nil, invalid("command does not operate on a queue")
	}
	current, err := ReadSession(ctx, db, session)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if current.Delegation != nil {
		switch request.Command.Data.(type) {
		case *protocol.CommandRemoveQueuedTurnPayload, *protocol.CommandWithdrawGuidancePayload:
			// Removing unconsumed input does not change the child's captured task.
		default:
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "child queued input is read-only")
		}
	}
	queue, err := ReadQueue(ctx, db, session)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	var events []protocol.Event
	if len(changed) == 1 && changed[0].Status == protocol.ConversationStatusCancelled {
		events, err = stoppedTurnActivity(ctx, db, changed[0], now)
	} else {
		events, err = activityEvent(ctx, db, session)
	}
	return protocol.Output{Kind: "queue", Data: protocol.ConversationQueueUpdate{Session: session, Queue: queue, Runs: changed}}, events, err
}
func ReadAgentCommand(ctx context.Context, db *sql.Conn, node protocol.NodeID, command protocol.Command) (protocol.Output, error) {
	return ReadAgentCommandForCaller(ctx, db, node, node, command)
}
func ReadAgentCommandForCaller(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, command protocol.Command) (protocol.Output, error) {
	switch v := command.Data.(type) {
	case *protocol.CommandListConversationAssetsPayload:
		value, err := ListConversationAssets(ctx, db, v.Session, v.Query)
		return protocol.Output{Kind: "conversation_assets", Data: value}, err
	case *protocol.CommandReadConversationPayload:
		if v.OpeningPreview {
			if v.CheckpointsOnly || v.Before != nil || v.Limit == 0 {
				return protocol.Output{}, invalid("opening preview requires recent history")
			}
			value, err := readOpeningPreview(ctx, db, v.Session, min(v.Limit, 3))
			return protocol.Output{Kind: "conversation", Data: value}, err
		}
		if v.CheckpointsOnly {
			value, err := readCheckpointHistory(ctx, db, v.Session, v.Before, v.Limit)
			return protocol.Output{Kind: "conversation", Data: value}, err
		}
		value, err := ReadConversation(ctx, db, v.Session, v.Before, v.Limit)
		return protocol.Output{Kind: "conversation", Data: value}, err
	case *protocol.CommandReadTurnPayload:
		value, err := ReadConversationTurn(ctx, db, v.Session, v.Turn, v.ExpectedRevision, v.Before, v.Limit)
		return protocol.Output{Kind: "turn_history", Data: value}, err
	case *protocol.CommandReadTurnCapturePayload:
		if _, err := visibleAgentRun(ctx, db, v.Session, v.Turn); err != nil {
			return protocol.Output{}, err
		}
		value, err := readTurnCapture(ctx, db, v.Turn)
		return protocol.Output{Kind: "queued_turn", Data: value}, err
	case *protocol.CommandReadQueuedTurnPayload:
		value, err := readQueuedMessage(ctx, db, v.Turn)
		return protocol.Output{Kind: "queued_message", Data: value}, err
	case *protocol.CommandReadConversationRunsPayload:
		value, err := readConversationRuns(ctx, db, *v)
		return protocol.Output{Kind: "conversation_runs", Data: value}, err
	case *protocol.CommandReadConversationRunPayload:
		revision, err := historyRevision(ctx, db, v.Session)
		if err != nil {
			return protocol.Output{}, err
		}
		if v.ExpectedRevision != nil {
			if err = checkRevision(revision, *v.ExpectedRevision); err != nil {
				return protocol.Output{}, err
			}
		}
		value, err := visibleAgentRun(ctx, db, v.Session, v.Turn)
		return protocol.Output{Kind: "conversation_run", Data: summarizeRun(value)}, err
	case *protocol.CommandReadToolDetailPayload:
		value, err := readAgentToolDetail(ctx, db, *v)
		return protocol.Output{Kind: "tool_detail", Data: value}, err
	case *protocol.CommandReadToolOutputPayload:
		if err := checkToolOutputCaller(ctx, db, caller, v.Turn); err != nil {
			return protocol.Output{}, err
		}
		value, err := readAgentToolOutput(ctx, db, *v)
		return protocol.Output{Kind: "tool_output", Data: value}, err
	case *protocol.CommandSearchConversationPayload:
		value, err := searchAgentConversation(ctx, db, v.Session, v.Query)
		return protocol.Output{Kind: "conversation_matches", Data: value}, err
	case *protocol.UsageQuery:
		value, err := readAgentUsage(ctx, db, node, *v)
		return protocol.Output{Kind: "usage", Data: value}, err
	case *protocol.CommandListStandingApprovalsPayload:
		value, err := ListStandingApprovals(ctx, db, *v, time.Now())
		return protocol.Output{Kind: "standing_approvals", Data: value}, err
	case protocol.CommandListStandingApprovalsPayload:
		value, err := ListStandingApprovals(ctx, db, v, time.Now())
		return protocol.Output{Kind: "standing_approvals", Data: value}, err
	}
	if command.Kind == "read_compaction_settings" {
		value, err := ReadCompaction(ctx, db)
		return protocol.Output{Kind: "compaction_settings", Data: value}, err
	}
	return protocol.Output{}, fault(protocol.ErrorCodeNotConfigured, "agent command is unavailable")
}
func summarizeRun(run protocol.ConversationRun) protocol.ConversationRunsSummary {
	value := protocol.DefaultConversationRunsSummary()
	value.Turn = run.Turn
	value.Sequence = run.Sequence
	value.Status = run.Status
	value.Origin = run.Origin
	if run.Error != nil {
		value.ErrorCode = &run.Error.Code
		if details := run.Error.Details; details != nil {
			switch request := details.Data.(type) {
			case protocol.FaultDetailsModelRequestPayload:
				value.ContextOverflow = request.ContextOverflow
			case *protocol.FaultDetailsModelRequestPayload:
				value.ContextOverflow = request.ContextOverflow
			}
		}
	}
	return value
}
func readConversationRuns(ctx context.Context, db *sql.Conn, input protocol.CommandReadConversationRunsPayload) (protocol.ConversationRunsPage, error) {
	value := protocol.DefaultConversationRunsPage()
	value.Session = input.Session
	if input.Limit == 0 {
		return value, invalid("run limit must be positive")
	}
	var err error
	if value.Revision, err = historyRevision(ctx, db, input.Session); err != nil {
		return value, err
	}
	boundary := uint64(1<<63 - 1)
	if input.Before != nil {
		run, e := visibleAgentRun(ctx, db, input.Session, *input.Before)
		if e != nil {
			return value, e
		}
		boundary = run.Sequence
	}
	runs, err := readBodies[protocol.ConversationRun](ctx, db, "SELECT a.body FROM conversation_turns h JOIN turns t ON t.id=h.turn JOIN agent_runs a ON a.turn=h.turn WHERE h.session=?1 AND t.rowid<?2 ORDER BY t.rowid DESC LIMIT ?3", input.Session.String(), boundary, min(input.Limit, 100)+1)
	if err != nil {
		return value, err
	}
	if len(runs) > int(min(input.Limit, 100)) {
		runs = runs[:min(input.Limit, 100)]
		id := runs[len(runs)-1].Turn
		value.NextBefore = &id
	}
	started, err := readBody[int64](ctx, db, "SELECT body FROM agent_state WHERE owner='node' AND key=?1", recoveredKey)
	if err != nil {
		return value, err
	}
	for _, run := range runs {
		if run.Session != input.Session {
			origin := run.Session
			run.Origin = &origin
		}
		summary := summarizeRun(run)
		summary.Recovered = started != nil && run.FinishedMs != nil && *run.FinishedMs < *started
		value.Runs = append(value.Runs, summary)
	}
	background := protocol.ConversationRunsBackground{}
	if err = db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM agent_background WHERE session=?1 AND state='running' AND (kind='agent' OR json_extract(body,'$.follow_up')=1)),
 (SELECT count(*) FROM agent_background WHERE session=?1 AND state='pending' AND delivery IS NOT NULL)+
 (SELECT count(*) FROM agent_background WHERE `+backgroundEligible+`)`, input.Session.String()).Scan(&background.Running, &background.Pending); err != nil {
		return value, err
	}
	value.Background = &background
	queue, err := ReadQueue(ctx, db, input.Session)
	value.QueueRevision = queue.Revision
	return value, err
}
