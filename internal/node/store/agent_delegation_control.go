package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type ChildState struct {
	Run         protocol.ConversationRun
	Response    *string
	Speaker     string
	SpeakerRole *protocol.RoleID
	Recipient   *protocol.TurnID
	Paused      bool
	Ready       bool
	// TurnLimit reports that the child's role action limit ended the run.
	TurnLimit bool
	// FileRevisions records the latest revision of each file mutated by this
	// child turn (empty string indicates deletion or unknown state).
	FileRevisions map[string]string
}

func ReleaseChildren(ctx context.Context, db *sql.Conn, parent protocol.TurnID, children []protocol.TurnID) ([]protocol.Event, error) {
	for _, turn := range children {
		origin, err := readDelegation(ctx, db, turn)
		if err != nil {
			return nil, err
		}
		if origin == nil || origin.Turn != parent {
			return nil, fault(protocol.ErrorCodePermissionDenied, "child release belongs to another turn")
		}
		if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET ready=1 WHERE turn=?1 AND json_extract(body,'$.status')='queued'", turn.String()); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// DetachChildren hands a turn's foreground children to background delivery
// when the turn makes no further model call. Their completion records then
// follow up like a background child's: as a notice, or with the next input.
func DetachChildren(ctx context.Context, db *sql.Conn, parent protocol.TurnID, children []protocol.TurnID) ([]protocol.Event, error) {
	if _, err := ReleaseChildren(ctx, db, parent, children); err != nil {
		return nil, err
	}
	owners := map[protocol.SessionID]bool{}
	for _, turn := range children {
		record, err := readBody[BackgroundRecord](ctx, db, "SELECT body FROM agent_background WHERE id=?1", "agent:"+turn.String())
		if err != nil {
			return nil, err
		}
		if record == nil || record.FollowUp || record.Task.State == protocol.ConversationBackgroundStateConsumed || record.Task.State == protocol.ConversationBackgroundStateDismissed {
			continue
		}
		record.FollowUp = true
		if err = saveBackgroundRecord(ctx, db, record); err != nil {
			return nil, err
		}
		owners[record.Task.Session] = true
	}
	return backgroundOwnerEvents(ctx, db, owners)
}

// StopChild stops the current execution of a child the parent turn's
// conversation owns, on the same path as a controller's stop_turn: the
// request is recorded for stop_reason. A child that is not queued or running
// is returned unchanged.
func StopChild(ctx context.Context, db *sql.Conn, parent protocol.TurnID, child protocol.SessionID, now time.Time) (protocol.ConversationRun, []protocol.Event, error) {
	run, err := ownedChild(ctx, db, parent, child, nil)
	if err != nil || run.Status != protocol.ConversationStatusQueued && run.Status != protocol.ConversationStatusRunning {
		return run, nil, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE agent_delegations SET stop_requested=1 WHERE turn=?1", run.Turn.String()); err != nil {
		return run, nil, err
	}
	if run, err = stopAgentTurn(ctx, db, run.Turn, now); err != nil {
		return run, nil, err
	}
	events, err := activityEvent(ctx, db, run.Session)
	return run, events, err
}

func ClaimChild(ctx context.Context, db *sql.Conn, turn protocol.TurnID, now time.Time) (*AgentInvocation, []protocol.Event, error) {
	origin, err := readDelegation(ctx, db, turn)
	if err != nil {
		return nil, nil, err
	}
	if origin == nil {
		return nil, nil, fault(protocol.ErrorCodeWrongTarget, "turn is not a delegated child")
	}
	run, err := ReadAgentRun(ctx, db, turn)
	if err != nil {
		return nil, nil, err
	}
	if run.Status != protocol.ConversationStatusQueued {
		return nil, nil, nil
	}
	parent, err := ReadAgentRun(ctx, db, origin.Turn)
	if err != nil {
		return nil, nil, err
	}
	settings, err := ReadTeamSettings(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	var active uint64
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM agent_runs a JOIN agent_delegations d ON d.turn=a.turn JOIN turns p ON p.id=d.parent_turn WHERE p.session=?1 AND json_extract(a.body,'$.status') IN ('running','stopping')", parent.Session.String()).Scan(&active); err != nil {
		return nil, nil, err
	}
	if active >= settings.ChildConcurrency {
		return nil, nil, nil
	}
	var next string
	err = db.QueryRowContext(ctx, "SELECT a.turn FROM agent_runs a JOIN agent_delegations d ON d.turn=a.turn JOIN turns t ON t.id=a.turn JOIN turns p ON p.id=d.parent_turn WHERE p.session=?1 AND a.ready=1 AND json_extract(a.body,'$.status')='queued' AND NOT EXISTS(SELECT 1 FROM agent_pending pending WHERE pending.turn=a.turn AND pending.recipient IS NULL) AND NOT EXISTS(SELECT 1 FROM agent_runs running JOIN turns current ON current.id=running.turn WHERE current.session=t.session AND json_extract(running.body,'$.status') IN ('running','stopping')) ORDER BY t.rowid LIMIT 1", parent.Session.String()).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if next != turn.String() {
		return nil, nil, nil
	}
	inv, events, err := claimAgentInvocation(ctx, db, turn, now)
	if err != nil {
		return inv, events, err
	}
	changed, err := activityEvent(ctx, db, parent.Session)
	events = append(events, changed...)
	return inv, events, err
}
func FinishQueuedChild(ctx context.Context, db *sql.Conn, turn protocol.TurnID, status protocol.ConversationStatus, failure *protocol.Fault, now time.Time) ([]protocol.Event, error) {
	origin, err := readDelegation(ctx, db, turn)
	if err != nil {
		return nil, err
	}
	if origin == nil || status != protocol.ConversationStatusCancelled && status != protocol.ConversationStatusInterrupted && status != protocol.ConversationStatusFailed {
		return nil, invalid("invalid queued child completion")
	}
	run, err := ReadAgentRun(ctx, db, turn)
	if err != nil {
		return nil, err
	}
	if run.FinishedMs != nil {
		return nil, nil
	}
	if run.StartedMs != nil || run.Status != protocol.ConversationStatusQueued && run.Status != protocol.ConversationStatusCancelled {
		return nil, fault(protocol.ErrorCodeConflict, "child execution is no longer queued")
	}
	_, events, err := FinishTurn(ctx, db, turn, status, failure, now)
	return events, err
}

// unstartedChild reports whether a queued turn is a child's own task. Guidance
// queued for a child has a pending row and shares its recipient's completion
// record, so it ends where it is stopped.
func unstartedChild(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (bool, error) {
	var value bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM agent_delegations WHERE turn=?1) AND NOT EXISTS(SELECT 1 FROM agent_pending WHERE turn=?1)", turn.String()).Scan(&value)
	return value, err
}

// SettleStoppedChildren finishes the queued children a controller stopped.
// stop_turn leaves such a run cancelled without a finish time; finishing it
// here closes its completion record and refreshes its parent. The store is the
// source, so a stopped child is settled whether or not the Runtime still
// holds its owner.
func SettleStoppedChildren(ctx context.Context, db *sql.Conn, now time.Time) ([]protocol.Event, error) {
	runs, err := readBodies[protocol.ConversationRun](ctx, db, "SELECT a.body FROM agent_runs a JOIN agent_delegations d ON d.turn=a.turn WHERE json_extract(a.body,'$.status')='cancelled' AND json_extract(a.body,'$.finished_ms') IS NULL")
	if err != nil {
		return nil, err
	}
	events := []protocol.Event{}
	for _, run := range runs {
		changed, err := FinishQueuedChild(ctx, db, run.Turn, protocol.ConversationStatusCancelled, nil, now)
		if err != nil {
			return nil, err
		}
		events = append(events, changed...)
	}
	return events, nil
}

// ConsumeStoppedChildren consumes the completion records of the child turns a
// stopped or failed parent turn cancelled. The parent's history already holds
// their cancellation, so the records never join a later message or start a
// notice turn.
func ConsumeStoppedChildren(ctx context.Context, db *sql.Conn, parent protocol.TurnID, children []protocol.TurnID) ([]protocol.Event, error) {
	owner, err := ReadAgentRun(ctx, db, parent)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, turn := range children {
		run, err := ReadAgentRun(ctx, db, turn)
		if err != nil {
			return nil, err
		}
		origin, err := readDelegation(ctx, db, turn)
		if err != nil {
			return nil, err
		}
		if origin == nil || origin.Session != owner.Session {
			return nil, fault(protocol.ErrorCodePermissionDenied, "child belongs to another parent session")
		}
		records, err := readBodies[BackgroundRecord](ctx, db, "SELECT body FROM agent_background WHERE kind='agent' AND source=?1 AND session=?2 AND state='pending' AND delivery IS NULL", run.Session.String(), owner.Session.String())
		if err != nil {
			return nil, err
		}
		for _, record := range records {
			if kind, ok := processStatusData[protocol.ConversationBackgroundKindAgentPayload](record.Task.Kind.Data); !ok || kind.Turn != turn {
				continue
			}
			record.Task.State = protocol.ConversationBackgroundStateConsumed
			if err = saveBackgroundRecord(ctx, db, &record); err != nil {
				return nil, err
			}
			changed = true
		}
	}
	if changed {
		return activityEvent(ctx, db, owner.Session)
	}
	return nil, nil
}

const childRunOrder = `CASE json_extract(a.body,'$.status') WHEN 'running' THEN 0 WHEN 'stopping' THEN 0 WHEN 'queued' THEN 1 ELSE 2 END,t.rowid DESC`

func ownedChild(ctx context.Context, db *sql.Conn, parent protocol.TurnID, child protocol.SessionID, exact *protocol.TurnID) (protocol.ConversationRun, error) {
	parentRun, err := activeAgentRun(ctx, db, parent)
	if err != nil {
		return protocol.ConversationRun{}, err
	}
	parentOrigin, err := foundingDelegation(ctx, db, parentRun.Session)
	if err != nil {
		return protocol.ConversationRun{}, err
	}
	founding, err := foundingDelegation(ctx, db, child)
	if err != nil {
		return protocol.ConversationRun{}, err
	}
	if parentOrigin == nil && founding == nil {
		// Usually a mistyped or merged session ID; name the recovery instead of
		// suggesting the child exists elsewhere.
		return protocol.ConversationRun{}, fault(protocol.ErrorCodeNotFound, "no subagent of this conversation has this session ID; list_subagents returns the exact IDs")
	}
	if parentOrigin != nil || founding.Session != parentRun.Session {
		return protocol.ConversationRun{}, fault(protocol.ErrorCodePermissionDenied, "child belongs to another parent session")
	}
	var run protocol.ConversationRun
	if exact != nil {
		run, err = ReadAgentRun(ctx, db, *exact)
	} else {
		var body []byte
		err = db.QueryRowContext(ctx, "SELECT a.body FROM agent_runs a JOIN turns t ON t.id=a.turn WHERE t.session=?1 AND json_extract(a.body,'$.joined') IS NULL ORDER BY "+childRunOrder+" LIMIT 1", child.String()).Scan(&body)
		if err == nil {
			err = json.Unmarshal(body, &run)
		}
	}
	if err != nil {
		return run, err
	}
	origin, err := readDelegation(ctx, db, run.Turn)
	if err != nil {
		return run, err
	}
	if run.Session != child || origin == nil || origin.Session != founding.Session || !sameAssistant(origin.Role, founding.Role) {
		return run, fault(protocol.ErrorCodePermissionDenied, "child execution belongs to another owner")
	}
	return run, nil
}
func ReadChildState(ctx context.Context, db *sql.Conn, parent protocol.TurnID, child protocol.SessionID, exact *protocol.TurnID) (ChildState, error) {
	return readChildState(ctx, db, parent, child, exact, true)
}

func readChildState(ctx context.Context, db *sql.Conn, parent protocol.TurnID, child protocol.SessionID, exact *protocol.TurnID, withFileRevisions bool) (ChildState, error) {
	state := ChildState{}
	var err error
	state.Run, err = ownedChild(ctx, db, parent, child, exact)
	if err != nil {
		return state, err
	}
	if state.Run.Status == protocol.ConversationStatusCompleted {
		state.Response, state.Speaker, state.SpeakerRole, err = childResponseWithSpeakerRole(ctx, db, state.Run.Turn)
		if err != nil {
			return state, err
		}
		if state.TurnLimit, err = childTurnLimitReached(ctx, db, state.Run.Turn); err != nil {
			return state, err
		}
	}
	if withFileRevisions && state.Run.Status != protocol.ConversationStatusQueued &&
		state.Run.Status != protocol.ConversationStatusRunning &&
		state.Run.Status != protocol.ConversationStatusStopping &&
		(state.Run.Status != protocol.ConversationStatusCancelled || state.Run.FinishedMs != nil) {
		state.FileRevisions, err = childFileRevisions(ctx, db, state.Run.Turn)
		if err != nil {
			return state, err
		}
	}
	if state.Run.Status == protocol.ConversationStatusQueued {
		if err = db.QueryRowContext(ctx, "SELECT ready FROM agent_runs WHERE turn=?1", state.Run.Turn.String()).Scan(&state.Ready); err != nil {
			return state, err
		}
	}
	queue, err := ReadQueue(ctx, db, child)
	state.Paused = queue.Paused
	return state, err
}

// childFileRevisions collects the final revision of every file modified by a
// child turn's committed tool receipts. An empty revision marks a deleted,
// moved-away or uncertain path so the parent drops any stale cached revision.
func childFileRevisions(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT body FROM agent_events WHERE turn=?1 AND json_extract(body,'$.kind')='message' AND json_extract(body,'$.provenance.author')='tool' ORDER BY sequence ASC", turn.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes map[string]string
	set := func(path, rev string) {
		if path == "" {
			return
		}
		if changes == nil {
			changes = map[string]string{}
		}
		changes[path] = rev
	}
	for rows.Next() {
		var body sql.RawBytes
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var record canonical.Record
		if err := json.Unmarshal(body, &record); err != nil {
			return nil, err
		}
		message := record.Message()
		if message == nil {
			continue
		}
		for _, block := range message.Content {
			response, ok := block.Data.(*canonical.ToolResponse)
			if !ok {
				if v, ok := block.Data.(canonical.ToolResponse); ok {
					response = &v
				} else {
					continue
				}
			}
			var value struct {
				Kind string
				Data struct {
					Path, Revision, From, To string
					Files                    []struct {
						Path, Destination, Revision string
						Kind                        protocol.ChangeKind
						Status                      protocol.ChangeStatus
					}
				}
			}
			if json.Unmarshal(response.Result.Value, &value) != nil {
				continue
			}
			switch value.Kind {
			case "file_changes":
				for _, file := range value.Data.Files {
					switch file.Status {
					case protocol.ChangeStatusUnknown:
						set(file.Path, "")
						set(file.Destination, "")
					case protocol.ChangeStatusApplied:
						switch file.Kind {
						case protocol.ChangeKindDeleted:
							set(file.Path, "")
						case protocol.ChangeKindRenamed:
							if file.Destination != "" {
								if prev, ok := changes[file.Path]; ok {
									set(file.Destination, prev)
								} else {
									set(file.Destination, "")
								}
							}
							set(file.Path, "")
						default:
							set(file.Path, file.Revision)
						}
					}
				}
			case "file_written":
				if response.Status == canonical.ToolSuccess && value.Data.Revision != "" {
					set(value.Data.Path, value.Data.Revision)
				}
			case "entry_trashed":
				if response.Status == canonical.ToolSuccess {
					set(value.Data.Path, "")
				}
			case "entry_moved":
				if response.Status == canonical.ToolSuccess {
					set(value.Data.From, "")
					set(value.Data.To, "")
				}
			}
		}
	}
	return changes, rows.Err()
}

// ChildTurnLimitSummary is the fallback when a limited child has no response.
const ChildTurnLimitSummary = "Stopped at its action limit before finishing; guide_agent can continue it."

// ChildTurnLimitNotice includes a bounded preview for callers that only see the
// notice. The separate response retains its own delivery and truncation limits.
func ChildTurnLimitNotice(response *string) string {
	if response == nil {
		return ChildTurnLimitSummary
	}
	const prefix = "Partial result at the action limit; guide_agent can continue this session.\n"
	return prefix + referencePrefix(*response, 512-len(prefix))
}

func childTurnLimitReached(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (bool, error) {
	var reached bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM agent_events WHERE turn=?1 AND json_extract(body,'$.metadata.runtime.notes.turn_limit')=1)", turn.String()).Scan(&reached)
	return reached, err
}

func childResponse(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (*string, error) {
	response, _, err := childResponseWithSpeaker(ctx, db, turn)
	return response, err
}

func childResponseWithSpeaker(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (*string, string, error) {
	response, speaker, _, err := childResponseWithSpeakerRole(ctx, db, turn)
	return response, speaker, err
}

func childResponseWithSpeakerRole(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (*string, string, *protocol.RoleID, error) {
	rows, err := db.QueryContext(ctx, "SELECT body FROM agent_events WHERE turn=?1 AND json_extract(body,'$.kind')='message' AND json_extract(body,'$.role')='assistant' ORDER BY sequence DESC", turn.String())
	if err != nil {
		return nil, "", nil, err
	}
	defer rows.Close()
	var fallback *string
	var fallbackSpeaker string
	var fallbackRole *protocol.RoleID
	for rows.Next() {
		var body sql.RawBytes
		if err := rows.Scan(&body); err != nil {
			return nil, "", nil, err
		}
		var record canonical.Record
		if err := json.Unmarshal(body, &record); err != nil {
			return nil, "", nil, err
		}
		message := record.Message()
		if message == nil || message.Role != canonical.Assistant {
			continue
		}
		var text strings.Builder
		valid := true
		for _, block := range message.Content {
			switch block.Kind {
			case "tool_request", "tool_response":
				valid = false
			case "text":
				if value, ok := block.Data.(*canonical.TextContent); ok {
					text.WriteString(value.Text)
				}
			}
		}
		if strings.TrimSpace(text.String()) == "" {
			continue
		}
		speaker := ""
		var speakerRole *protocol.RoleID
		if p := record.Metadata.Presentation; p != nil && record.Provenance.Author == "assistant" &&
			(record.Metadata.Runtime == nil || record.Metadata.Runtime.UserVisible) {
			speaker = p.Speaker
			speakerRole = p.SpeakerRole
		}
		if valid {
			value := text.String()
			return &value, speaker, speakerRole, nil
		}
		// If the child stopped on a tool-calling step (for example at its
		// turn limit) with no pure final reply, fall back to its latest
		// assistant text while still stripping all tool and thinking blocks.
		if fallback == nil {
			value := text.String()
			fallback, fallbackSpeaker, fallbackRole = &value, speaker, speakerRole
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", nil, err
	}
	return fallback, fallbackSpeaker, fallbackRole, nil
}
func PendingGuidance(ctx context.Context, db *sql.Conn, recipient protocol.TurnID) (bool, error) {
	ids, err := pendingTurns(ctx, db, "SELECT p.turn FROM agent_pending p JOIN agent_runs a ON a.turn=p.turn JOIN turns t ON t.id=p.turn WHERE p.recipient=?1 AND json_extract(a.body,'$.status')='queued' ORDER BY p.position,t.rowid", recipient.String())
	if err != nil || len(ids) == 0 {
		return false, err
	}
	target, err := ReadAgentRun(ctx, db, recipient)
	if err != nil {
		return false, err
	}
	if target.Status != protocol.ConversationStatusRunning || RoutedFollowUpTurn(target) {
		return false, nil
	}
	checker := newGuidanceConsumability(target)
	for _, id := range ids {
		run, err := ReadAgentRun(ctx, db, id)
		if err != nil {
			return false, err
		}
		ok, err := checker.canConsume(ctx, db, run)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// GuideChild guides or resumes a child of the parent turn. identity is the
// recorded call, guide_agent or a package tool bound to agents.guide, and
// locates it in the conversation; arguments are the ones that execute, which
// such a package tool prepares.
func GuideChild(ctx context.Context, db *sql.Conn, node protocol.NodeID, parent protocol.TurnID, identity canonical.ToolIdentity, arguments json.RawMessage, overlap bool, now time.Time) (ChildState, *AgentInvocation, []protocol.Event, error) {
	var args struct {
		Session *protocol.SessionID `json:"session"`
		Message string              `json:"message"`
		Overlap *bool               `json:"overlap"`
	}
	if operation, err := delegationOperation(ctx, db, parent, identity.Name); err != nil {
		return ChildState{}, nil, nil, err
	} else if operation != protocol.ToolOperationGuideAgent {
		return ChildState{}, nil, nil, invalid("invalid child guidance tool")
	}
	if err := protocol.DecodeObject(arguments, &args, []string{"session", "message"}, true); err != nil || args.Session == nil {
		return ChildState{}, nil, nil, invalid("invalid child guidance arguments")
	}
	state, err := readChildState(ctx, db, parent, *args.Session, nil, false)
	if err != nil {
		return state, nil, nil, err
	}
	if state.Run.Status == protocol.ConversationStatusStopping {
		return state, nil, nil, fault(protocol.ErrorCodeConflict, "child is stopping")
	}
	recipient := state.Run.Turn
	state.Recipient = &recipient
	if state.Run.Status == protocol.ConversationStatusRunning {
		inv, events, err := delegateAgent(ctx, db, node, parent, identity, arguments, nil, true, false, now, &state.Run)
		if err == nil {
			state.Run = inv.Run
		}
		return state, nil, events, err
	}
	inv, events, err := DelegatePrepared(ctx, db, node, parent, identity, arguments, nil, false, overlap, now)
	if err != nil {
		return state, nil, events, err
	}
	state.Run = inv.Run
	return state, &inv, events, nil
}
