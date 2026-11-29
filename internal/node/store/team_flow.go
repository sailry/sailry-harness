package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func applyTeamRole(settings *turnSettings, id protocol.RoleID) error {
	for _, role := range settings.turn.Roles.Profiles {
		if role.ID != id {
			continue
		}
		settings.turn.Roles.ReplySpeaker = role.Name
		if step := settings.turn.Roles.FlowStep; step != nil && step.Kind == "" && !settings.turn.Roles.ExplicitLead {
			// An implicit lead coordinates with the squad's model and permissions.
			return nil
		}
		cfg, provider, err := groupRoleConfig(settings.turn.Config, settings.turn.Roles, role)
		if err != nil {
			return err
		}
		if provider != nil {
			settings.provider, err = encode(provider)
			if err != nil {
				return err
			}
		}
		settings.turn.Config = cfg
		settings.configOverride, err = encode(cfg)
		return err
	}
	return invalid("squad actor is absent from the frozen roster")
}

func beginTeamFlow(ctx context.Context, db *sql.Conn, turn protocol.QueuedTurn, settings turnSettings) error {
	roles := turn.Roles
	flow := protocol.TeamFlowRun{
		Session: turn.Session, Turn: turn.ID, Team: *roles.Team, Lead: roles.Lead,
		Steps: slices.Clone(roles.Flow.Steps), MaxRounds: roles.Flow.RoundLimit(),
		Round: 1, Current: -1, Status: protocol.TeamFlowRunning, Revision: 1,
		Attempts: []protocol.TeamFlowAttempt{{Step: -1, Round: 1, Role: roles.Lead, Turn: turn.ID, Status: "running"}},
	}
	for _, role := range roles.Profiles {
		flow.Members = append(flow.Members, protocol.RoleReference{ID: role.ID, Revision: role.Revision})
	}
	body, err := encode(flow)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO team_flow_runs(root,session,active_turn,base_config,base_provider,body) VALUES(?1,?2,?1,?3,?4,?5)", turn.ID.String(), turn.Session.String(), settings.flowBaseConfig, settings.flowBaseProvider, body)
	return err
}

// ReadTeamFlow returns an exact run, or the latest admitted run on this session.
func ReadTeamFlow(ctx context.Context, db *sql.Conn, session protocol.SessionID, root *protocol.TurnID) (*protocol.TeamFlowRun, error) {
	if err := CheckSessionAccess(ctx, db, session); err != nil {
		return nil, err
	}
	var turn any
	if root != nil {
		turn = root.String()
	}
	flow, err := readBody[protocol.TeamFlowRun](ctx, db, `SELECT f.body FROM team_flow_runs f JOIN turns t ON t.id=f.root WHERE f.session=?1 AND (?2 IS NULL OR f.root=?2) ORDER BY t.rowid DESC LIMIT 1`, session.String(), turn)
	if flow == nil && err == nil {
		return nil, fault(protocol.ErrorCodeNotFound, "squad flow does not exist")
	}
	return flow, err
}

// ReportTeamStep binds a verdict to the executing turn. A completed turn and
// its verdict are settled together before another member is admitted.
func ReportTeamStep(ctx context.Context, db *sql.Conn, turn protocol.TurnID, passed bool, result string) error {
	result = strings.TrimSpace(result)
	if result == "" || len(result) > 16*1024 {
		return invalid("a squad step report requires 1 to 16384 bytes of detail")
	}
	if _, err := activeAgentRun(ctx, db, turn); err != nil {
		return err
	}
	var existing sql.NullBool
	var prior sql.NullString
	err := db.QueryRowContext(ctx, "SELECT passed,result FROM team_flow_runs WHERE active_turn=?1", turn.String()).Scan(&existing, &prior)
	if errors.Is(err, sql.ErrNoRows) {
		return invalid("this turn does not own an active squad step")
	}
	if err != nil {
		return err
	}
	if existing.Valid {
		if existing.Bool == passed && prior.String == result {
			return nil
		}
		return fault(protocol.ErrorCodeConflict, "the step has already reported its outcome")
	}
	_, err = db.ExecContext(ctx, "UPDATE team_flow_runs SET passed=?2,result=?3 WHERE active_turn=?1", turn.String(), passed, result)
	return err
}

func settleStoppedTeamFlow(ctx context.Context, db *sql.Conn, run protocol.ConversationRun, now time.Time) ([]protocol.Event, error) {
	node, err := nodeIdentity(ctx, db)
	if err != nil {
		return nil, err
	}
	return settleTeamFlow(ctx, db, node, run, now)
}

func settleTeamFlow(ctx context.Context, db *sql.Conn, node protocol.NodeID, run protocol.ConversationRun, now time.Time) ([]protocol.Event, error) {
	var body []byte
	var passed sql.NullBool
	var result sql.NullString
	err := db.QueryRowContext(ctx, "SELECT body,passed,result FROM team_flow_runs WHERE active_turn=?1", run.Turn.String()).Scan(&body, &passed, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var flow protocol.TeamFlowRun
	if err = json.Unmarshal(body, &flow); err != nil {
		return nil, err
	}
	actor, err := OriginalTurnUser(ctx, db, flow.Turn)
	if err != nil {
		return nil, err
	}
	user, err := ResolveUser(ctx, db, actor.ID)
	if err != nil {
		return nil, err
	}
	ctx = WithCapturedUser(WithUser(ctx, user), actor.ID)
	last := &flow.Attempts[len(flow.Attempts)-1]
	last.Result = result.String
	switch {
	case run.Status != protocol.ConversationStatusCompleted || !passed.Valid:
		last.Status = "failed"
		if run.Error != nil {
			last.Result = run.Error.Message
		} else if last.Result == "" {
			last.Result = "The step ended without a confirmed result."
		}
	case !passed.Bool:
		last.Status = "rejected"
	default:
		last.Status = "passed"
	}
	detail := last.Result
	switch {
	case last.Status == "failed":
		flow.Status = protocol.TeamFlowAwaitingDecision
	case flow.Pending != nil:
		detail = applyTeamFlowControl(&flow, *flow.Pending, detail)
	case last.Status == "passed":
		flow.Current++
	case last.Status == "rejected" && flow.Current >= 0 && flow.Steps[flow.Current].Kind != protocol.TeamFlowImplement && flow.Round < flow.MaxRounds:
		implementation := flow.Current - 1
		for implementation >= 0 && flow.Steps[implementation].Kind != protocol.TeamFlowImplement {
			implementation--
		}
		if implementation < 0 || slices.Contains(flow.SkipSteps, implementation) {
			flow.Status = protocol.TeamFlowAwaitingDecision
			break
		}
		flow.Current = implementation
		flow.Round++
	default:
		flow.Status = protocol.TeamFlowAwaitingDecision
	}
	return advanceTeamFlow(ctx, db, node, &flow, detail, nil, now)
}

// A new step inherits the root's admitted user, workspace, provider, plugins
// and hooks. Configuration edits made while a review ran do not retarget it.
func queueTeamStep(ctx context.Context, db *sql.Conn, node protocol.NodeID, flow *protocol.TeamFlowRun, prior string) (protocol.TurnID, error) {
	var zero protocol.TurnID
	settings, err := readTurnSettings(ctx, db, flow.Turn)
	if err != nil {
		return zero, err
	}
	var cfg []byte
	if err = db.QueryRowContext(ctx, "SELECT base_config,base_provider FROM team_flow_runs WHERE root=?1", flow.Turn.String()).Scan(&cfg, &settings.provider); err != nil {
		return zero, err
	}
	if err = json.Unmarshal(cfg, &settings.turn.Config); err != nil {
		return zero, err
	}
	step := protocol.TeamFlowStep{Role: flow.Lead}
	instruction := "Break the owner's request into concrete handoffs for the configured squad steps."
	if flow.Current >= 0 {
		step = flow.Steps[flow.Current]
		instruction = fmt.Sprintf("Carry out the squad's %s step (%d of %d), round %d of %d.", step.Kind, flow.Current+1, len(flow.Steps), flow.Round, flow.MaxRounds)
	}
	settings.flowContinuation = true
	settings.turn.Roles.FlowStep = &step
	if err = applyTeamRole(&settings, step.Role); err != nil {
		return zero, err
	}
	input := protocol.DefaultConversationInput()
	input.Text = instruction
	if prior != "" {
		input.Text += "\n\nPrevious step report:\n" + prior
	}
	session, err := ReadSession(ctx, db, flow.Session)
	if err != nil {
		return zero, err
	}
	request := protocol.NewRequest(node, protocol.Command{Kind: "submit_turn", Data: &protocol.CommandSubmitTurnPayload{Session: flow.Session, ExpectedRevision: session.Revision, Message: input}})
	body, err := encode(request)
	if err != nil {
		return zero, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'completed')", node[:], request.ID.String(), body); err != nil {
		return zero, err
	}
	turn, err := insertAgentTurn(ctx, db, node, request, session, settings, true)
	if err != nil {
		return zero, err
	}
	output := protocol.Output{Kind: "queued_turn", Data: turn}
	outcome, err := encode(protocol.Result[protocol.Output, protocol.Fault]{Ok: &output})
	if err != nil {
		return zero, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE requests SET result=?3 WHERE caller=?1 AND id=?2", node[:], request.ID.String(), string(outcome)); err != nil {
		return zero, err
	}
	// Finish the admitted workflow before later user messages already in the queue.
	if _, err = db.ExecContext(ctx, `UPDATE agent_pending SET position=(SELECT coalesce(min(p.position),0)-1 FROM agent_pending p JOIN turns t ON t.id=p.turn WHERE t.session=?1) WHERE turn=?2`, flow.Session.String(), turn.ID.String()); err != nil {
		return zero, err
	}
	flow.Attempts = append(flow.Attempts, protocol.TeamFlowAttempt{Step: flow.Current, Round: flow.Round, Role: step.Role, Turn: turn.ID, Status: "running"})
	return turn.ID, nil
}

func advanceTeamFlow(ctx context.Context, db *sql.Conn, node protocol.NodeID, flow *protocol.TeamFlowRun, detail string, replaced *protocol.TurnID, now time.Time) ([]protocol.Event, error) {
	var active any
	if flow.Status == protocol.TeamFlowRunning {
		for slices.Contains(flow.SkipSteps, flow.Current) {
			skipTeamFlowStep(flow)
		}
		if flow.Current >= len(flow.Steps) {
			flow.Status = protocol.TeamFlowCompleted
			flow.SkipSteps = nil
		} else {
			// A legacy snapshot can name an unavailable actor. Retain the
			// settled turn even if admission has to undo part of the next one.
			if _, err := db.ExecContext(ctx, "SAVEPOINT squad_handoff"); err != nil {
				return nil, err
			}
			turn, err := queueTeamStep(ctx, db, node, flow, detail)
			if err != nil {
				reason, ok := errors.AsType[*protocol.Fault](err)
				if !ok {
					return nil, err
				}
				switch reason.Code {
				case protocol.ErrorCodeInvalidRequest, protocol.ErrorCodeNotConfigured, protocol.ErrorCodeNotFound, protocol.ErrorCodePermissionDenied, protocol.ErrorCodeConflict, protocol.ErrorCodeRevisionConflict:
				default:
					return nil, err
				}
				if _, err := db.ExecContext(ctx, "ROLLBACK TO squad_handoff"); err != nil {
					return nil, err
				}
				role := flow.Lead
				if flow.Current >= 0 {
					role = flow.Steps[flow.Current].Role
				}
				detail = reason.Message
				flow.Status = protocol.TeamFlowAwaitingDecision
				flow.Attempts = append(flow.Attempts, protocol.TeamFlowAttempt{Step: flow.Current, Round: flow.Round, Role: role, Status: "failed", Result: detail})
			} else {
				active = turn.String()
				if replaced != nil {
					// An owner restarted a stopped step. The new queue entry already
					// advances its revision; release only the automatic hold.
					if _, err := db.ExecContext(ctx, `UPDATE agent_queues SET paused=0,pause_reason=NULL
						WHERE session=?1 AND paused=1 AND pause_reason IN ('stopped','interrupted')
						AND EXISTS (SELECT 1 FROM agent_runs WHERE turn=?2 AND json_extract(body,'$.status') IN ('cancelled','interrupted'))`,
						flow.Session.String(), replaced.String()); err != nil {
						return nil, err
					}
				}
			}
			if _, err := db.ExecContext(ctx, "RELEASE squad_handoff"); err != nil {
				return nil, err
			}
		}
	}
	return saveTeamFlow(ctx, db, flow, active, detail, now)
}

func saveTeamFlow(ctx context.Context, db *sql.Conn, flow *protocol.TeamFlowRun, active any, detail string, now time.Time) ([]protocol.Event, error) {
	flow.QueuePaused = false
	if active != nil {
		if err := db.QueryRowContext(ctx, "SELECT paused FROM agent_queues WHERE session=?1", flow.Session.String()).Scan(&flow.QueuePaused); err != nil {
			return nil, err
		}
	}
	flow.Revision++
	body, err := encode(flow)
	if err != nil {
		return nil, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE team_flow_runs SET active_turn=?2,passed=NULL,result=NULL,body=?3 WHERE root=?1", flow.Turn.String(), active, body); err != nil {
		return nil, err
	}
	return projectTeamFlow(ctx, db, flow, detail, now)
}

// Refresh projections only when a queued squad step starts or its pause changes.
func refreshSquadQueuePauses(ctx context.Context, db *sql.Conn, session *protocol.SessionID, now time.Time) ([]protocol.Event, error) {
	var target any
	if session != nil {
		target = session.String()
	}
	flows, err := readBodies[protocol.TeamFlowRun](ctx, db, `SELECT f.body FROM team_flow_runs f JOIN agent_queues q ON q.session=f.session JOIN agent_runs a ON a.turn=f.active_turn
		WHERE (?1 IS NULL OR f.session=?1) AND coalesce(json_extract(f.body,'$.queue_paused'),0) != (q.paused AND json_extract(a.body,'$.status')='queued')`, target)
	if err != nil {
		return nil, err
	}
	var events []protocol.Event
	for i := range flows {
		flow := &flows[i]
		origin, err := OriginalTurnUser(ctx, db, flow.Turn)
		if err != nil {
			return nil, err
		}
		owner, err := ResolveUser(ctx, db, origin.ID)
		if err != nil {
			return nil, err
		}
		flow.QueuePaused = !flow.QueuePaused
		flow.Revision++
		body, err := encode(flow)
		if err != nil {
			return nil, err
		}
		if _, err = db.ExecContext(ctx, "UPDATE team_flow_runs SET body=?2 WHERE root=?1", flow.Turn.String(), body); err != nil {
			return nil, err
		}
		changes, err := projectTeamFlow(WithCapturedUser(WithUser(ctx, owner), origin.ID), db, flow, "", now)
		if err != nil {
			return nil, err
		}
		events = append(events, changes...)
	}
	return events, nil
}

func projectTeamFlow(ctx context.Context, db *sql.Conn, flow *protocol.TeamFlowRun, detail string, now time.Time) ([]protocol.Event, error) {
	events, err := activityEvent(ctx, db, flow.Session)
	if err != nil {
		return nil, err
	}
	var work *protocol.ProjectTaskWork
	work, err = readBody[protocol.ProjectTaskWork](ctx, db, "SELECT body FROM project_task_work WHERE session=?1 AND turn=?2", flow.Session.String(), flow.Turn.String())
	if err != nil || work == nil {
		return events, err
	}
	work.Flow = flow
	work.State = protocol.ProjectTaskWorkInProgress
	if flow.Status != protocol.TeamFlowRunning {
		work.State = protocol.ProjectTaskWorkSubmitted
	}
	if detail != "" {
		work.Detail = detail
	}
	for i := len(flow.Attempts) - 1; i >= 0; i-- {
		a := flow.Attempts[i]
		if a.Turn == (protocol.TurnID{}) || a.Status == "running" {
			continue
		}
		run, err := ReadAgentRun(ctx, db, a.Turn)
		if err != nil {
			return nil, err
		}
		work.ReportTurn = &a.Turn
		if run.StartedMs != nil {
			work.ReportTurnStartedAt = *run.StartedMs
		}
		break
	}
	if err = updateProjectTaskWork(ctx, db, work, now); err != nil {
		return nil, err
	}
	captureTeamFlowWork(ctx, *work)
	return append(events, projectTaskWorkChanged(work.ID)), nil
}

func controlTeamFlow(ctx context.Context, db *sql.Conn, node protocol.NodeID, input protocol.CommandControlTeamFlowPayload, now time.Time) (*protocol.TeamFlowRun, []protocol.Event, error) {
	flow, err := ReadTeamFlow(ctx, db, input.Session, &input.Turn)
	if err != nil {
		return nil, nil, err
	}
	session, err := ReadSession(ctx, db, input.Session)
	if err != nil {
		return nil, nil, err
	}
	if session.Archived && session.Association.IsDirectoryDiscussion() {
		return nil, nil, fault(protocol.ErrorCodePermissionDenied, "this conversation is read-only history")
	}
	if err = checkRevision(flow.Revision, input.ExpectedRevision); err != nil {
		return nil, nil, err
	}
	rootOwner, err := OriginalTurnUser(ctx, db, flow.Turn)
	if err != nil {
		return nil, nil, err
	}
	owner, err := ResolveUser(ctx, db, rootOwner.ID)
	if err != nil {
		return nil, nil, err
	}
	actor, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	if actor.ID != owner.ID {
		return nil, nil, fault(protocol.ErrorCodePermissionDenied, "only the owner may control this squad flow")
	}
	ctx = WithCapturedUser(WithUser(ctx, owner), rootOwner.ID)
	if input.Step < -1 || input.Step >= len(flow.Steps) {
		return nil, nil, invalid("squad step is outside this flow")
	}
	switch input.Action {
	case "retry", "skip", "reassign":
	default:
		return nil, nil, invalid("unknown squad step action")
	}
	if !flow.CanControlStep(input.Step, input.Action) {
		if flow.Pending != nil && input.Step <= flow.Current {
			return nil, nil, fault(protocol.ErrorCodeBusy, "a squad control already awaits the active turn")
		}
		return nil, nil, fault(protocol.ErrorCodeConflict, "this action cannot change the selected step in its current state")
	}
	if (input.Role != nil) != (input.Action == "reassign") {
		return nil, nil, invalid("a replacement member is required only for reassignment")
	}
	control := protocol.TeamFlowControl{Action: input.Action, Step: input.Step}
	if input.Role != nil {
		if !slices.ContainsFunc(flow.Members, func(m protocol.RoleReference) bool { return m.ID == *input.Role }) {
			return nil, nil, invalid("replacement must belong to the frozen squad")
		}
		control.Role = *input.Role
	}
	switch {
	case input.Step > flow.Current:
		if input.Action == "skip" {
			index, _ := slices.BinarySearch(flow.SkipSteps, input.Step)
			flow.SkipSteps = slices.Insert(flow.SkipSteps, index, input.Step)
		} else {
			flow.Steps[input.Step].Role = control.Role
		}
	case flow.Status == protocol.TeamFlowRunning:
		flow.Pending = &control
	default:
		detail := ""
		var replaced *protocol.TurnID
		if n := len(flow.Attempts); n > 0 {
			last := flow.Attempts[n-1]
			detail = last.Result
			if flow.Status == protocol.TeamFlowAwaitingDecision && last.Status == "failed" && last.Turn != (protocol.TurnID{}) {
				replaced = &last.Turn
			}
		}
		detail = applyTeamFlowControl(flow, control, detail)
		events, err := advanceTeamFlow(ctx, db, node, flow, detail, replaced, now)
		if err == nil && replaced != nil && flow.Status == protocol.TeamFlowRunning && !flow.QueuePaused {
			var changes []protocol.Event
			changes, err = refreshSquadQueuePauses(ctx, db, &flow.Session, now)
			events = append(events, changes...)
		}
		return flow, events, err
	}
	// A queued control or a change to a later step must preserve the active
	// turn, its verdict, and any decision the owner has not yet resolved.
	flow.Revision++
	body, err := encode(flow)
	if err != nil {
		return nil, nil, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE team_flow_runs SET body=?2 WHERE root=?1", flow.Turn.String(), body); err != nil {
		return nil, nil, err
	}
	events, err := projectTeamFlow(ctx, db, flow, "", now)
	return flow, events, err
}

const ownerSkippedStep = "Step skipped by the owner."

func skipTeamFlowStep(flow *protocol.TeamFlowRun) {
	flow.Attempts = append(flow.Attempts, protocol.TeamFlowAttempt{
		Step: flow.Current, Round: flow.Round, Role: flow.Steps[flow.Current].Role,
		Status: "skipped", Result: ownerSkippedStep,
	})
	flow.Current++
}

func applyTeamFlowControl(flow *protocol.TeamFlowRun, control protocol.TeamFlowControl, detail string) string {
	flow.Current, flow.Status, flow.Pending = control.Step, protocol.TeamFlowRunning, nil
	if control.Action != "skip" {
		if i, found := slices.BinarySearch(flow.SkipSteps, control.Step); found {
			flow.SkipSteps = slices.Delete(flow.SkipSteps, i, i+1)
		}
	}
	switch control.Action {
	case "reassign":
		flow.Steps[control.Step].Role = control.Role
	case "skip":
		skipTeamFlowStep(flow)
		return ownerSkippedStep
	}
	return detail
}
