package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const routedFollowUpOrigin = "harness.project-task-follow-up"

// An origin is only an isolation marker. The immutable request, local task and pairing authorize the turn.
func RoutedFollowUpTurn(run protocol.ConversationRun) bool {
	return run.TurnOrigin != nil && run.TurnOrigin.Module == routedFollowUpOrigin
}

func checkRoutedExecutor(work *protocol.ProjectTaskWork, roles protocol.RoleSnapshot) bool {
	var current protocol.ProjectTaskWork
	recordProjectTaskExecutor(&current, roles)
	switch {
	case work.Team != nil:
		return current.Team != nil && current.Team.ID == work.Team.ID
	case work.Role != nil:
		return current.Role != nil && current.Role.ID == work.Role.ID
	default:
		return work.ModelExecutor && current.ModelExecutor
	}
}

// Unlike an ordinary conversation, isolated work cannot retain the tool roster of a removed or revised worker.
func checkFollowUpCatalog(ctx context.Context, db *sql.Conn, s protocol.Session) error {
	if s.Roles.Team != nil {
		if _, err := readSelectedTeam(ctx, db, protocol.TeamSelection{ID: s.Roles.Team.ID, Revision: &s.Roles.Team.Revision}); err != nil {
			return err
		}
	}
	for _, role := range s.Roles.Profiles {
		if _, err := readSelectedRole(ctx, db, protocol.RoleReference{ID: role.ID, Revision: role.Revision}); err != nil {
			return err
		}
	}
	return nil
}

// FollowUpExecutor resolves the authenticated peer to its own user and the founding turn, not to an owner declared by the sender. All queue checks and insertion use one write transaction.
func FollowUpExecutor(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, b protocol.ProjectTaskFollowUpBinding, queue bool, request protocol.Request) (protocol.TurnID, []protocol.Event, error) {
	var zero protocol.TurnID
	peer, err := SyncPeer(ctx, db, node, caller, "source")
	if err != nil {
		return zero, nil, err
	}
	ctx = WithUser(ctx, peer.User)
	work, err := readProjectTaskWorkForSession(ctx, db, peer.User.ID, b.Session)
	if err != nil {
		return zero, nil, err
	}
	if work == nil || work.ID != b.Task || work.Turn == nil || b.Revision == 0 {
		return zero, nil, projectTaskDenied()
	}
	var allowed bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_task_work w JOIN turns t ON t.id=w.turn JOIN sessions s ON s.id=w.session WHERE w.id=? AND w.session=? AND w.owner=? AND s.owner=w.owner AND w.execution_stopped=0 AND t.caller=?)`, b.Task.String(), b.Session.String(), peer.User.ID.String(), caller[:]).Scan(&allowed)
	if err != nil {
		return zero, nil, err
	}
	if !allowed {
		return zero, nil, projectTaskDenied()
	}
	if err = checkWorktreeAccess(ctx, db, work.Worktree, true); err != nil {
		return zero, nil, err
	}
	session, err := ReadSession(ctx, db, b.Session)
	if err != nil {
		return zero, nil, err
	}
	if session.Archived || session.Project == nil || *session.Project != work.Project || session.Worktree != work.Worktree || !checkRoutedExecutor(work, session.Roles) || validateTaskTurnSession(session, b.Permission) != nil {
		return zero, nil, projectTaskDenied()
	}
	fp, err := hex.DecodeString(b.Fingerprint)
	if err != nil || len(fp) != 32 && (queue || b.Fingerprint != "") {
		return zero, nil, invalid("invalid follow-up fingerprint")
	}
	if err = checkFollowUpCatalog(ctx, db, session); err != nil {
		return zero, nil, err
	}
	if !queue {
		if work.State != protocol.ProjectTaskWorkSubmitted || work.Revision != b.Revision {
			return zero, nil, fault(protocol.ErrorCodeRevisionConflict, "the project task delivery has changed")
		}
		return zero, nil, nil
	}
	var existing string
	var prior []byte
	err = db.QueryRowContext(ctx, `SELECT turn,fingerprint FROM project_task_followups WHERE task=? AND revision=?`, b.Task.String(), b.Revision).Scan(&existing, &prior)
	if err == nil {
		if hex.EncodeToString(prior) != b.Fingerprint {
			return zero, nil, fault(protocol.ErrorCodeRevisionConflict, "delivery already has a different correction")
		}
		id, e := protocol.ParseTurnID(existing)
		return id, nil, e
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return zero, nil, err
	}
	if work.State != protocol.ProjectTaskWorkSubmitted || work.Revision != b.Revision {
		return zero, nil, fault(protocol.ErrorCodeRevisionConflict, "the project task delivery has changed")
	}
	settings, err := captureTurnSettings(ctx, db, node, session, protocol.ConversationRunKindTask)
	if err != nil {
		return zero, nil, err
	}
	if !checkRoutedExecutor(work, settings.turn.Roles) || !allowsTaskTurnPermission(settings.turn.Config.Permission, b.Permission) {
		return zero, nil, projectTaskDenied()
	}
	settings.turn.Config.Permission = b.Permission
	settings.configOverride, err = encode(settings.turn.Config)
	if err != nil {
		return zero, nil, err
	}
	raw, err := encode(request)
	if err != nil {
		return zero, nil, err
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO requests(caller,id,body,status) VALUES(?,?,?,'completed')`, caller[:], request.ID.String(), raw); err != nil {
		return zero, nil, err
	}
	turn, err := insertAgentTurn(ctx, db, caller, request, session, settings, true)
	if err != nil {
		return zero, nil, err
	}
	run, err := ReadAgentRun(ctx, db, turn.ID)
	if err != nil {
		return zero, nil, err
	}
	run.TurnOrigin = &protocol.TurnOrigin{Module: routedFollowUpOrigin}
	if err = putAgentRun(ctx, db, run); err != nil {
		return zero, nil, err
	}
	empty, err := encode(protocol.DefaultConversationInput())
	if err != nil {
		return zero, nil, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET input=? WHERE turn=?", empty, turn.ID.String()); err != nil {
		return zero, nil, err
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO project_task_followups(task,revision,fingerprint,turn) VALUES(?,?,?,?)`, b.Task.String(), b.Revision, fp, turn.ID.String()); err != nil {
		return zero, nil, err
	}
	activity, err := readActivity(ctx, db, session.ID)
	return turn.ID, []protocol.Event{{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: turn}}}, err
}

// FollowUpExecution checks the local authority again on both sides of the network round trip. No writer is held while waiting for the controller.
func FollowUpExecution(ctx context.Context, db *sql.Conn, node protocol.NodeID, inv *AgentInvocation) (protocol.ProjectTaskFollowUpBinding, error) {
	var b protocol.ProjectTaskFollowUpBinding
	var raw []byte
	err := db.QueryRowContext(ctx, `SELECT r.body FROM turns t JOIN requests r ON r.id=t.request AND r.caller=t.caller JOIN project_task_followups f ON f.turn=t.id WHERE t.id=? AND t.caller=?`, inv.Run.Turn.String(), inv.Caller[:]).Scan(&raw)
	if err != nil {
		return b, err
	}
	var req protocol.Request
	if err = json.Unmarshal(raw, &req); err != nil {
		return b, err
	}
	v, ok := req.Command.Data.(*protocol.ProjectTaskFollowUpBinding)
	if !ok || req.Command.Kind != "queue_project_task_follow_up" || v.Session != inv.Session.ID || v.Permission != inv.Turn.Config.Permission || inv.ProjectTask == nil || !checkRoutedExecutor(inv.ProjectTask, inv.Turn.Roles) {
		return b, projectTaskDenied()
	}
	run, err := ReadAgentRun(ctx, db, inv.Run.Turn)
	if err != nil {
		return b, err
	}
	if run.Status != protocol.ConversationStatusRunning {
		return b, projectTaskDenied()
	}
	_, _, err = FollowUpExecutor(ctx, db, node, inv.Caller, *v, false, protocol.Request{})
	if err != nil {
		return b, err
	}
	session, err := ReadSession(ctx, db, v.Session)
	if err != nil {
		return b, err
	}
	if !withinSessionPermissions(session.Config, inv.Turn.Config) {
		return b, projectTaskDenied()
	}
	return *v, nil
}

// Quarantine removes unconsumed input so queue resume, send-now and edits cannot repurpose a refusal.
func QuarantineFollowUp(ctx context.Context, db *sql.Conn, run protocol.ConversationRun) error {
	if !RoutedFollowUpTurn(run) {
		return nil
	}
	_, err := db.ExecContext(ctx, "DELETE FROM agent_pending WHERE turn=?", run.Turn.String())
	return err
}

// AllowsRoutedTaskPermission applies the same execution levels as local task turns.
func AllowsRoutedTaskPermission(ceiling, requested protocol.Permission) bool {
	return allowsTaskTurnPermission(ceiling, requested)
}
