package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// LockDecision claims the owner before a decision transaction can wait for
// COMMIT. Expiry uses the same owner, so it cannot overtake a claimed answer.
func (r *Runtime) LockDecision(command protocol.Command) func() {
	if command.Kind != "resolve_approval" && command.Kind != "resolve_question" {
		return func() {}
	}
	r.decisions.Lock()
	return r.decisions.Unlock
}

const interactionWait = 120 * time.Second

func (r *Runtime) deadline(ctx context.Context, duration time.Duration) (<-chan struct{}, context.CancelFunc) {
	timer, cancel := context.WithCancel(ctx)
	expired := make(chan struct{})
	go func() {
		if r.clock.Sleep(timer, duration) == nil {
			close(expired)
		}
	}()
	return expired, cancel
}
func toolIdentity(call canonical.ToolRequest) canonical.ToolIdentity {
	return canonical.ToolIdentity{ID: &call.ID, Name: call.Name, Arguments: call.Arguments}
}

func approvalIdentity(call canonical.ToolRequest, tool *Tool) canonical.ToolIdentity {
	if tool != nil && tool.PrivateArguments {
		return canonical.ToolIdentity{ID: &call.ID, Name: call.Name, Arguments: json.RawMessage(privateArgumentsMarker)}
	}
	return toolIdentity(call)
}

func (r *Runtime) callApprovalPending(ctx context.Context, inv *store.AgentInvocation, approval protocol.ConversationApproval, toolName string, args json.RawMessage) {
	if r.onApprovalPending == nil {
		return
	}
	defer func() {
		if rec := recover(); rec != nil {
			logging.Emit(slog.LevelError, slog.String("area", "agent"), slog.String("operation", "approval_pending_callback"), slog.String("phase", logging.Failed),
				slog.String("session", inv.Session.ID.String()), slog.String("turn", inv.Run.Turn.String()), slog.String("exception", fmt.Sprintf("panic: %v", rec)))
		}
	}()
	r.onApprovalPending(ctx, inv, approval, toolName, args)
}
func (r *Runtime) approval(x *execution, step context.Context, call canonical.ToolRequest, tool *Tool) (bool, error) {
	defer x.timeline.span(phaseExcluded, call.ID)()
	var value protocol.ConversationApproval
	publication := r.LockPublication()
	if err := context.Cause(step); err != nil {
		publication()
		return false, err
	}
	err := r.db.Write(x.ctx, func(db *sql.Conn) error {
		var changes []protocol.Event
		var err error
		value, changes, err = store.BeginApproval(x.ctx, db, x.inv.Run.Turn, approvalIdentity(call, tool), tool.Binding, r.clock.Now())
		if err != nil {
			return err
		}
		if tool.ConfigureApproval != nil {
			value, err = tool.ConfigureApproval(x.ctx, db, call, value)
			if err != nil {
				return err
			}
		}
		if standing, standingEvents, matched, err := store.TryConsumeStandingApproval(x.ctx, db, value, tool.Binding, r.clock.Now()); err != nil {
			return err
		} else if matched {
			value = standing
			refreshed, err := store.ApprovalActivityEvents(x.ctx, db, value.Session)
			if err != nil {
				return err
			}
			changes = append(refreshed, standingEvents...)
		}
		if err = store.ScheduleTimedApproval(x.ctx, db, &value, r.clock.Now().Add(interactionWait).UnixMilli()); err != nil {
			return err
		}
		if tool.Binding != nil && tool.Binding.ProjectTaskPolicy && value.Source == protocol.ConversationApprovalSourceProject {
			changes, err = store.ApprovalActivityEvents(x.ctx, db, value.Session)
			if err != nil {
				return err
			}
		}
		_, err = store.RecordEvents(x.ctx, db, r.node, changes)
		return err
	})
	if err != nil {
		publication()
		return false, err
	}
	r.publish()
	r.feed.Publish(value.Session, protocol.ConversationChange{Kind: "approval", Data: value})
	if x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil {
		r.RefreshCommitted((*x.inv.Session.Delegation).Session, x.inv.Run.Turn)
	}
	publication()
	smartAutoReview := value.State == protocol.ConversationApprovalStatePending &&
		x.inv.Turn.Config.Permission == protocol.PermissionSmart &&
		x.inv.ProjectTask == nil &&
		x.inv.Provider != nil &&
		r.model != nil
	if smartAutoReview {
		inv := x.inv
		approval := value
		toolName := call.Name
		args := append(json.RawMessage(nil), call.Arguments...)
		obsCtx := x.ctx
		r.workers.Add(1)
		go func() {
			defer r.workers.Done()
			handled := func() (ok bool) {
				defer func() {
					if rec := recover(); rec != nil {
						logging.Emit(slog.LevelError, slog.String("area", "agent"), slog.String("operation", "smart_approval_review"), slog.String("phase", logging.Failed),
							slog.String("session", inv.Session.ID.String()), slog.String("turn", inv.Run.Turn.String()), slog.String("exception", fmt.Sprintf("panic: %v", rec)))
						ok = false
					}
				}()
				return r.reviewSmartApproval(x, approval, toolName, args)
			}()
			if handled || obsCtx.Err() != nil {
				return
			}
			// Automated Smart Permission review could not reach a verdict;
			// surface a manual approval alert now that human input is needed.
			r.notifyManualApprovalFallback(x, approval)
			r.callApprovalPending(obsCtx, inv, approval, toolName, args)
		}()
	} else if value.State == protocol.ConversationApprovalStatePending && r.onApprovalPending != nil {
		inv := x.inv
		approval := value
		toolName := call.Name
		args := append(json.RawMessage(nil), call.Arguments...)
		obsCtx := x.ctx
		r.workers.Add(1)
		go func() {
			defer r.workers.Done()
			r.callApprovalPending(obsCtx, inv, approval, toolName, args)
		}()
	}
	expired, cancel := r.deadline(x.ctx, interactionWait)
	defer cancel()
	for value.State == protocol.ConversationApprovalStatePending {
		select {
		case <-step.Done():
			if Steered(step) && x.ctx.Err() == nil {
				if _, err := r.settleApprovalWait(x, step, value.ID); err != nil {
					return false, err
				}
			}
			return false, context.Cause(step)
		case <-x.wake:
			err = r.db.Read(x.ctx, func(db *sql.Conn) error {
				var err error
				value, err = store.ReadApproval(x.ctx, db, value.ID)
				return err
			})
		case <-expired:
			value, err = r.settleApprovalWait(x, step, value.ID)
		}
		if err != nil {
			return false, err
		}
	}
	if Steered(step) && value.State == protocol.ConversationApprovalStateCancelled {
		return false, errQueuedSteer
	}
	if value.State != protocol.ConversationApprovalStateApproved {
		return false, nil
	}
	publication = r.LockPublication()
	defer publication()
	if err := context.Cause(step); err != nil {
		return false, err
	}
	var request protocol.RequestID
	err = r.db.Write(x.ctx, func(db *sql.Conn) error {
		result, err := db.ExecContext(x.ctx, "UPDATE agent_approvals SET claimed=1 WHERE id=?1 AND claimed=0 AND json_extract(body,'$.state')='approved'", value.ID.String())
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "tool approval is unavailable or already used"}
		}
		var id string
		if err = db.QueryRowContext(x.ctx, "SELECT request FROM agent_approvals WHERE id=?1", value.ID.String()).Scan(&id); err != nil {
			return err
		}
		request, err = protocol.ParseRequestID(id)
		return err
	})
	if err == nil && tool.Approved != nil {
		tool.Approved(call, value.ID, request)
	}
	return err == nil, err
}

func (r *Runtime) settleApprovalWait(x *execution, step context.Context, id protocol.ApprovalID) (protocol.ConversationApproval, error) {
	r.decisions.Lock()
	defer r.decisions.Unlock()
	publication := r.LockPublication()
	defer publication()
	var value protocol.ConversationApproval
	var changed bool
	err := r.db.Write(x.ctx, func(db *sql.Conn) error {
		var changes []protocol.Event
		var err error
		if step.Err() == nil {
			value, changes, err = store.ResolveTimedApproval(x.ctx, db, id, r.clock.Now())
		} else {
			value, changes, err = store.ExpireApproval(x.ctx, db, id)
		}
		if err != nil {
			return err
		}
		changed = len(changes) != 0
		_, err = store.RecordEvents(x.ctx, db, r.node, changes)
		return err
	})
	if err == nil && changed {
		if !Steered(step) && value.State == protocol.ConversationApprovalStateCancelled {
			x.observedMu.Lock()
			x.observed.Expired++
			x.observedMu.Unlock()
		}
		r.publish()
		r.feed.Publish(value.Session, protocol.ConversationChange{Kind: "approval", Data: value})
		if x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil {
			r.RefreshCommitted((*x.inv.Session.Delegation).Session, x.inv.Run.Turn)
		}
	}
	return value, err
}
func (r *Runtime) question(x *execution, step context.Context, call canonical.ToolRequest) ToolResult {
	var spec protocol.ConversationQuestionSpec
	if err := json.Unmarshal(call.Arguments, &spec); err != nil {
		return invalidTool("invalid question arguments")
	}
	defer x.timeline.span(phaseExcluded, call.ID)()
	var value protocol.ConversationQuestion
	publication := r.LockPublication()
	if err := step.Err(); err != nil {
		publication()
		return toolFault(err)
	}
	err := r.db.Write(x.ctx, func(db *sql.Conn) error {
		var changes []protocol.Event
		var err error
		value, changes, err = store.BeginQuestion(x.ctx, db, x.inv.Run.Turn, toolIdentity(call))
		if err == nil && spec.Input.Kind == "choice" {
			err = store.ScheduleTimedChoice(x.ctx, db, &value, r.clock.Now().Add(interactionWait).UnixMilli())
		}
		if err != nil {
			return err
		}
		_, err = store.RecordEvents(x.ctx, db, r.node, changes)
		return err
	})
	if err != nil {
		publication()
		return toolFault(err)
	}
	r.publish()
	r.feed.Publish(value.Session, protocol.ConversationChange{Kind: "question", Data: value})
	if x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil {
		r.RefreshCommitted((*x.inv.Session.Delegation).Session, x.inv.Run.Turn)
	}
	publication()
	var expired <-chan struct{}
	if spec.Input.Kind != "plan" {
		var cancel context.CancelFunc
		expired, cancel = r.deadline(x.ctx, interactionWait)
		defer cancel()
	}
	for value.State.Kind == "pending" {
		select {
		case <-step.Done():
			if !Steered(step) || x.ctx.Err() != nil {
				return toolFault(step.Err())
			}
			value, err = r.settleQuestionWait(x, step, value.ID)
		case <-x.wake:
			err = r.db.Read(x.ctx, func(db *sql.Conn) error {
				var err error
				value, err = store.ReadQuestion(x.ctx, db, value.ID)
				return err
			})
		case <-expired:
			value, err = r.settleQuestionWait(x, step, value.ID)
		}
		if err != nil {
			return toolFault(err)
		}
	}
	result := map[string]any{"status": value.State.Kind}
	if value.State.Kind == "timed_out" {
		result["source"] = "automatic_timeout"
		result["question"] = value.ID
		result["answers"] = []string{}
		result["recommendations"] = []any{}
		if spec.Input.Kind == "choice" {
			choice := spec.Input.Data.(*protocol.ConversationQuestionInputChoicePayload)
			result["recommendations"] = []any{map[string]any{"index": 0, "option": choice.Options[0]}}
		}
	} else if value.State.Kind == "answered" {
		if value.AutoAtMs > 0 {
			result["source"] = "automatic_recommendation"
		}
		answer := value.State.Data.(*protocol.ConversationQuestionAnswer)
		switch answer.Kind {
		case "text":
			result["answer"] = *answer.Data.(*string)
		case "choices":
			selection := answer.Data.(*protocol.ConversationQuestionAnswerChoicesPayload)
			options := spec.Input.Data.(*protocol.ConversationQuestionInputChoicePayload)
			answers := []string{}
			for _, i := range selection.Selected {
				answers = append(answers, options.Options[i])
			}
			if selection.Other != nil {
				answers = append(answers, *selection.Other)
			}
			result["answers"] = answers
		case "plan":
			result["status"] = "accepted"
			result["coding_turn"] = answer.Data.(*protocol.ConversationQuestionAnswerPlanPayload).Turn
		}
	}
	return ToolResult{Value: result}
}

func (r *Runtime) settleQuestionWait(x *execution, step context.Context, id protocol.QuestionID) (protocol.ConversationQuestion, error) {
	r.decisions.Lock()
	defer r.decisions.Unlock()
	publication := r.LockPublication()
	defer publication()
	settle := store.ExpireQuestion
	expired := !Steered(step)
	if !expired {
		settle = store.CancelQuestion
	}
	var value protocol.ConversationQuestion
	var changed bool
	err := r.db.Write(x.ctx, func(db *sql.Conn) error {
		var changes []protocol.Event
		var err error
		if step.Err() == nil {
			value, changes, err = store.ResolveTimedChoice(x.ctx, db, id, r.clock.Now().UnixMilli())
		} else {
			value, changes, err = settle(x.ctx, db, id)
		}
		if err != nil {
			return err
		}
		changed = len(changes) != 0
		_, err = store.RecordEvents(x.ctx, db, r.node, changes)
		return err
	})
	if err == nil && changed {
		if expired && value.State.Kind == "timed_out" {
			x.observedMu.Lock()
			x.observed.Expired++
			x.observedMu.Unlock()
		}
		r.publish()
		r.feed.Publish(value.Session, protocol.ConversationChange{Kind: "question", Data: value})
		if x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil {
			r.RefreshCommitted((*x.inv.Session.Delegation).Session, x.inv.Run.Turn)
		}
	}
	return value, err
}
