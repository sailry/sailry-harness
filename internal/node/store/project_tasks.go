package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strconv"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func projectTaskApprovalBinding(binding *ApprovalBinding) bool {
	return binding != nil && binding.Operation != nil && *binding.Operation == protocol.ToolOperationStartProjectTask
}

type projectTaskApproval struct {
	Input    protocol.StartProjectTaskInput `json:"input"`
	Worktree protocol.WorktreeID            `json:"worktree"`
}

// PrepareProjectTaskApproval freezes the displayed request and resolves the
// selected worktree before a user can approve the operation.
func PrepareProjectTaskApproval(ctx context.Context, db *sql.Conn, approval protocol.ConversationApproval, input protocol.StartProjectTaskInput) error {
	ctx, err := projectTaskSource(ctx, db, approval.Session, approval.Turn)
	if err != nil {
		return err
	}
	if approval.Source != protocol.ConversationApprovalSourceUser || approval.State != protocol.ConversationApprovalStatePending || approval.CanRemember {
		return projectTaskDenied()
	}
	settings, err := readTurnCapture(ctx, db, approval.Turn)
	if err != nil {
		return err
	}
	if settings.Config.Mode == protocol.WorkModePlan {
		return fault(protocol.ErrorCodePermissionDenied, "planning turns cannot start project tasks")
	}
	call, err := approvalRequest(ctx, db, approval)
	if err != nil {
		return err
	}
	var displayed protocol.StartProjectTaskInput
	if err = protocol.DecodeObject(call.Arguments, &displayed, []string{"project", "message"}, true); err != nil {
		return invalid("invalid project task arguments")
	}
	if !sameProjectTaskInput(input, displayed) {
		return projectTaskDenied()
	}
	if err = validateAgentInput(protocol.ConversationInput{Text: input.Message}); err != nil {
		return err
	}
	worktree, err := projectTaskTarget(ctx, db, input.Project, input.Worktree)
	if err != nil {
		return err
	}
	body, err := encode(projectTaskApproval{Input: displayed, Worktree: worktree})
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "UPDATE agent_approvals SET prepared=?2 WHERE id=?1", approval.ID.String(), body)
	return err
}

func sameProjectTaskInput(a, b protocol.StartProjectTaskInput) bool {
	return a.Project == b.Project && a.Title == b.Title && a.Message == b.Message &&
		(a.Worktree == nil && b.Worktree == nil || a.Worktree != nil && b.Worktree != nil && *a.Worktree == *b.Worktree)
}

func projectTaskTarget(ctx context.Context, db *sql.Conn, project protocol.ProjectID, worktree *protocol.WorktreeID) (protocol.WorktreeID, error) {
	if err := CheckProjectAccess(ctx, db, project, false); err != nil {
		return protocol.WorktreeID{}, err
	}
	var active bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects p WHERE p.id=?1 AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id))`, project.String()).Scan(&active); err != nil {
		return protocol.WorktreeID{}, err
	}
	if !active {
		return protocol.WorktreeID{}, fault(protocol.ErrorCodeNotFound, "project is unavailable")
	}
	var selected string
	if err := selectProjectWorktree(ctx, db, project, worktree).Scan(&selected); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return protocol.WorktreeID{}, fault(protocol.ErrorCodeNotFound, "worktree does not belong to the selected project")
		}
		return protocol.WorktreeID{}, err
	}
	return protocol.ParseWorktreeID(selected)
}

// StartProjectTask admits a normal project conversation and its first turn in
// the caller's write transaction. The claimed approval supplies the request ID.
func StartProjectTask(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, source protocol.SessionID, parent protocol.TurnID, approval protocol.ApprovalID, requestID protocol.RequestID, input protocol.StartProjectTaskInput) (protocol.ProjectTaskProgress, []protocol.Event, error) {
	var result protocol.ProjectTaskProgress
	ctx, err := projectTaskSource(ctx, db, source, parent)
	if err != nil {
		return result, nil, err
	}
	draft := protocol.DefaultConversationStart()
	draft.Project, draft.Worktree, draft.Title, draft.Message.Text = &input.Project, input.Worktree, input.Title, input.Message
	if err = validateAgentInput(draft.Message); err != nil {
		return result, nil, err
	}
	// Use the ordinary queued-input envelope. Only this path writes the
	// private origin record, and no model-facing input can set its provenance.
	request := protocol.NewRequest(node, protocol.Command{Kind: "start_session", Data: &draft})
	request.ID = requestID
	if err = admittedToolRequest(ctx, db, parent, approval, request); err != nil {
		return result, nil, err
	}
	binding, err := readApprovalBinding(ctx, db, approval)
	if err != nil {
		return result, nil, err
	}
	if !projectTaskApprovalBinding(binding) || binding.Owner != (protocol.PluginReference{}) {
		return result, nil, projectTaskDenied()
	}
	decision, err := ReadApproval(ctx, db, approval)
	if err != nil {
		return result, nil, err
	}
	if decision.Source != protocol.ConversationApprovalSourceUser || decision.CanRemember || decision.Choice == nil || decision.Choice.Kind != "once" {
		return result, nil, projectTaskDenied()
	}
	var prepared []byte
	if err = db.QueryRowContext(ctx, "SELECT prepared FROM agent_approvals WHERE id=?1", approval.String()).Scan(&prepared); err != nil {
		return result, nil, err
	}
	var snapshot *projectTaskApproval
	if err = json.Unmarshal(prepared, &snapshot); err != nil {
		return result, nil, err
	}
	if snapshot == nil || !sameProjectTaskInput(snapshot.Input, input) {
		return result, nil, projectTaskDenied()
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return result, nil, err
	}
	var caller protocol.NodeID
	var callerBytes []byte
	if err = db.QueryRowContext(ctx, "SELECT caller FROM turns WHERE id=?1", parent.String()).Scan(&callerBytes); err != nil {
		return result, nil, err
	}
	if len(callerBytes) != len(caller) {
		return result, nil, invalid("invalid caller identity")
	}
	copy(caller[:], callerBytes)
	previous, err := admission.Admit(ctx, db, caller, request, encoded)
	if err != nil {
		return result, nil, err
	}
	if previous != nil {
		if previous.Fault != nil {
			return result, nil, previous.Fault
		}
		queued, ok := previous.Output.Data.(*protocol.QueuedTurn)
		if !ok {
			return result, nil, projectTaskDenied()
		}
		result, err = projectTaskProgress(ctx, db, source, queued.Session, &parent)
		return result, nil, err
	}
	if _, err = projectTaskTarget(ctx, db, input.Project, &snapshot.Worktree); err != nil {
		return result, nil, err
	}
	settings, err := readTurnSettings(ctx, db, parent)
	if err != nil {
		return result, nil, err
	}
	config := settings.turn.Config
	if config.Mode == protocol.WorkModePlan {
		return result, nil, projectTaskDenied()
	}
	// Do not carry the source's assistant, connection or module settings into
	// a project. Preserve its work mode and never elevate Ask or export Full.
	config.Assistant, config.Resource, config.Options = nil, nil, nil
	if config.Permission == protocol.PermissionFull {
		config.Permission = protocol.PermissionProject
	}
	// Keep the actual provider and model already frozen on the source turn;
	// do not resolve the current default, team lead, or latest role revisions.
	var provider *protocol.ConversationProvider
	if err = json.Unmarshal(settings.provider, &provider); err != nil {
		return result, nil, err
	}
	if provider == nil || provider.ID != config.Provider || !provider.Enabled {
		return result, nil, fault(protocol.ErrorCodeNotConfigured, "source turn has no usable captured model")
	}
	credential := config.Credential
	if credential == nil {
		credential = provider.Credential
	}
	if credential != nil && credential.Node != node {
		return result, nil, fault(protocol.ErrorCodeNotConfigured, "project tasks require a model channel configured on this Node")
	}
	roles := settings.turn.Roles
	roles.ReplySpeaker = "" // The new prompt is not an addressed team message.
	sessionInput := protocol.CommandCreateSessionPayload{Project: draft.Project, Worktree: &snapshot.Worktree}
	output, _, err := insertProfiledSession(ctx, db, node, profile, sessionInput, config, nil, &roles)
	if err != nil {
		return result, nil, err
	}
	session := output.Data.(protocol.Session)
	if draft.Title != "" {
		output, _, err = renameSession(ctx, db, protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: draft.Title})
		if err != nil {
			return result, nil, err
		}
		session = output.Data.(protocol.Session)
	}
	settings.turn.Config, settings.turn.Revision, settings.turn.Roles = config, session.Revision, roles
	settings.turn.Kind, settings.configOverride = protocol.ConversationRunKindTask, nil
	settings.turn.Plugins, err = captureTurnPlugins(ctx, db, nil)
	if err != nil {
		return result, nil, err
	}
	queued, err := insertAgentTurn(ctx, db, caller, request, session, settings, true)
	if err != nil {
		return result, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO project_tasks(session,turn,source_turn) VALUES(?1,?2,?3)", session.ID.String(), queued.ID.String(), parent.String()); err != nil {
		return result, nil, err
	}
	if err = admission.Complete(ctx, db, caller, request.ID, link.Response{Output: protocol.Output{Kind: "queued_turn", Data: queued}}); err != nil {
		return result, nil, err
	}
	session, err = ReadSession(ctx, db, session.ID)
	if err != nil {
		return result, nil, err
	}
	result = protocol.ProjectTaskProgress{
		Session: session.ID, Turn: queued.ID, Project: input.Project, Worktree: session.Worktree,
		Source: source, SourceTurn: parent, Status: protocol.ConversationStatusQueued, Title: session.Activity.Title,
	}
	session.ProjectTask = nil // Project events attach the origin only for the recipient who owns it.
	return result, []protocol.Event{{Kind: "task_started", Data: protocol.EventTaskStartedPayload{Session: &session, Turn: queued}}}, nil
}

func ReadProjectTask(ctx context.Context, db *sql.Conn, source protocol.SessionID, current protocol.TurnID, target protocol.SessionID) (protocol.ProjectTaskProgress, error) {
	ctx, err := projectTaskSource(ctx, db, source, current)
	if err != nil {
		return protocol.ProjectTaskProgress{}, err
	}
	return projectTaskProgress(ctx, db, source, target, nil)
}

// ListProjectTasks pages the persisted receipts, independent of request-ledger
// retention or which source turn is currently running.
func ListProjectTasks(ctx context.Context, db *sql.Conn, source protocol.SessionID, current protocol.TurnID, input protocol.ReadProjectTaskInput) (protocol.ProjectTaskPage, error) {
	page := protocol.ProjectTaskPage{Tasks: []protocol.ProjectTaskProgress{}}
	limit := uint16(20)
	if input.Limit != nil {
		limit = *input.Limit
	}
	if limit == 0 || limit > 50 {
		return page, invalid("project task list limit is invalid")
	}
	upper := int64(math.MaxInt64)
	if input.Before != nil {
		before, err := strconv.ParseInt(*input.Before, 10, 64)
		if err != nil || before < 1 || strconv.FormatInt(before, 10) != *input.Before {
			return page, invalid("project task list cursor is invalid")
		}
		upper = before - 1
	}
	ctx, err := projectTaskSource(ctx, db, source, current)
	if err != nil {
		return page, err
	}
	user, _ := UserFromContext(ctx)
	rows, err := db.QueryContext(ctx, projectTaskRows+` AND s.rowid<=?3 ORDER BY s.rowid DESC LIMIT ?4`,
		source.String(), user.ID.String(), upper, int(limit)+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		if len(page.Tasks) == int(limit) {
			cursor := strconv.FormatInt(last, 10)
			page.NextBefore = &cursor
			break
		}
		progress, order, err := scanProjectTask(rows, source)
		if err != nil {
			return page, err
		}
		last = order
		page.Tasks = append(page.Tasks, progress)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return page, err
	}
	for i := range page.Tasks {
		if page.Tasks[i].Title == "" {
			title, err := activityTitle(ctx, db, page.Tasks[i].Session)
			if err != nil {
				return page, err
			}
			page.Tasks[i].Title = shortTitle(title)
		}
	}
	return page, nil
}

func projectTaskSource(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID) (context.Context, error) {
	if _, ok := UserFromContext(ctx); !ok {
		return ctx, projectTaskDenied()
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return ctx, err
	}
	run, err := activeAgentRun(ctx, db, turn)
	if err != nil {
		return ctx, err
	}
	if run.Session != session || run.Kind != protocol.ConversationRunKindTask {
		return ctx, projectTaskDenied()
	}
	var active bool
	if err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions s JOIN conversation_turns h ON h.session=s.id
	WHERE s.id=?1 AND h.turn=?2 AND s.owner=?3 AND s.state='active' AND NOT EXISTS(SELECT 1 FROM agent_delegations WHERE turn=h.turn))`,
		session.String(), turn.String(), user.ID.String()).Scan(&active); err != nil {
		return ctx, err
	}
	if !active {
		return ctx, projectTaskDenied()
	}
	if err = CheckSessionAccess(ctx, db, session); err != nil {
		return ctx, err
	}
	original, err := OriginalTurnUser(ctx, db, turn)
	if err != nil {
		return ctx, err
	}
	actor, err := ResolveUser(ctx, db, original.ID)
	if err != nil {
		return ctx, err
	}
	if actor.ID != user.ID {
		return ctx, projectTaskDenied()
	}
	return WithCapturedUser(WithUser(ctx, user), original.ID), nil
}

// Shared-project access is not task authority. Require both the exact source
// conversation and the task's owner before reading any progress.
// sessionAccessPredicate uses the same owner argument (?2).
const projectTaskRows = `SELECT s.id,s.rowid,task.turn,task.source_turn,s.project,a.body,
	coalesce(json_extract(title.body,'$'),''),coalesce(q.paused,0) AND json_extract(a.body,'$.status')='queued'
	FROM turns origin JOIN project_tasks task ON task.source_turn=origin.id
	JOIN sessions s ON s.id=task.session JOIN projects p ON p.id=s.project
	JOIN agent_runs a ON a.turn=task.turn
	LEFT JOIN agent_state title ON title.owner=s.id AND title.key='` + sessionTitleKey + `'
	LEFT JOIN agent_queues q ON q.session=s.id
	WHERE origin.session=?1 AND s.owner=?2 AND s.state!='removed'
	AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id) AND ` + sessionAccessPredicate

func projectTaskProgress(ctx context.Context, db *sql.Conn, source, session protocol.SessionID, parent *protocol.TurnID) (protocol.ProjectTaskProgress, error) {
	user, _ := UserFromContext(ctx) // projectTaskSource refreshed the actor.
	var sourceTurn any
	if parent != nil {
		sourceTurn = parent.String()
	}
	row := db.QueryRowContext(ctx, projectTaskRows+` AND s.id=?3 AND (?4 IS NULL OR origin.id=?4)`,
		source.String(), user.ID.String(), session.String(), sourceTurn)
	result, _, err := scanProjectTask(row, source)
	if errors.Is(err, sql.ErrNoRows) {
		return result, projectTaskDenied()
	}
	if err != nil {
		return result, err
	}
	if result.Title == "" {
		title, err := activityTitle(ctx, db, session)
		if err != nil {
			return result, err
		}
		result.Title = shortTitle(title)
	}
	// Reuse the bounded public reply projection, excluding hidden messages,
	// thinking, tool outputs and later turns of the target conversation.
	reply, err := readReferenceOverviewReply(ctx, db, session, result.Turn)
	if reply != nil {
		result.Reply = reply.Text
	}
	return result, err
}

func scanProjectTask(row interface{ Scan(...any) error }, source protocol.SessionID) (protocol.ProjectTaskProgress, int64, error) {
	result := protocol.ProjectTaskProgress{Source: source}
	var session, turn, origin, project, title string
	var order int64
	var body []byte
	if err := row.Scan(&session, &order, &turn, &origin, &project, &body, &title, &result.Paused); err != nil {
		return result, order, err
	}
	var err error
	if result.Session, err = protocol.ParseSessionID(session); err != nil {
		return result, order, err
	}
	if result.Turn, err = protocol.ParseTurnID(turn); err != nil {
		return result, order, err
	}
	if result.SourceTurn, err = protocol.ParseTurnID(origin); err != nil {
		return result, order, err
	}
	if result.Project, err = protocol.ParseProjectID(project); err != nil {
		return result, order, err
	}
	var run protocol.ConversationRun
	if err = json.Unmarshal(body, &run); err != nil {
		return result, order, err
	}
	result.Status, result.Worktree, result.Title = run.Status, run.Worktree, shortTitle(title)
	if run.Error != nil {
		result.Error = &protocol.Fault{Code: run.Error.Code, Message: run.Error.Message}
	}
	return result, order, nil
}

func projectTaskDenied() error {
	return fault(protocol.ErrorCodePermissionDenied, "project task is unavailable to this conversation and owner")
}
