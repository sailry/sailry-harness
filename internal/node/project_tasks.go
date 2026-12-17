package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (call *scopedToolCall) projectTask(op protocol.ToolOperation, args json.RawMessage, board bool) error {
	args = store.NormalizeProjectTaskArguments(args)
	switch op {
	case protocol.ToolOperationStartProjectTask:
		var input protocol.StartProjectTaskInput
		if err := protocol.DecodeObject(args, &input, []string{"project", "message"}, true); err == nil && !input.HasSourceSettings() && input.Project != (protocol.ProjectID{}) &&
			(board || input.Item == nil && input.Revision == nil) &&
			((input.Item == nil) == (input.Revision == nil)) && (input.Item == nil || *input.Item > 0 && *input.Revision > 0) {
			call.projectStart = &input
			return nil
		}
	case protocol.ToolOperationCreateProjectTodo:
		if !board {
			var input protocol.StartProjectTaskInput
			if err := protocol.DecodeObject(args, &input, []string{"message"}, true); err == nil && !input.HasSourceSettings() &&
				input.Item == nil && input.Revision == nil &&
				(input.Project != (protocol.ProjectID{}) || input.Worktree == nil) {
				call.projectStart = &input
				call.legacyTodo = true
				return nil
			}
			break
		}
		var input protocol.CreateProjectTodoInput
		if err := protocol.DecodeObject(args, &input, []string{"project", "title", "message"}, true); err == nil &&
			input.Project != (protocol.ProjectID{}) && strings.TrimSpace(input.Title) != "" && strings.TrimSpace(input.Message) != "" {
			call.projectCreate = &input
			return nil
		}
	case protocol.ToolOperationAssignProjectTaskOwner:
		var input protocol.AssignProjectTaskOwnerInput
		if err := protocol.DecodeObject(args, &input, []string{"project", "item", "revision"}, true); err == nil &&
			input.Project != (protocol.ProjectID{}) && input.Item != 0 && input.Revision != 0 {
			call.projectAssign = &input
			return nil
		}
	case protocol.ToolOperationReadProjectTask:
		var input protocol.ReadProjectTaskInput
		if err := protocol.DecodeObject(args, &input, nil, true); err == nil &&
			(board || input.Project == nil && input.Item == nil) && validProjectTaskRead(input) {
			call.projectRead = &input
			return nil
		}
	case protocol.ToolOperationReportProjectTask:
		var input protocol.ReportProjectTaskInput
		if err := protocol.DecodeObject(args, &input, []string{"state", "detail"}, true); err == nil {
			call.projectReport = &input
			return nil
		}
	}
	return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid project task arguments"}
}

func (call scopedToolCall) matchesTaskBoardProject(association *protocol.ConversationAssociation, references []protocol.ConversationReference) bool {
	if leadProject, ok := association.ProjectLeadID(); ok {
		switch {
		case call.projectCreate != nil:
			return call.projectCreate.Project == leadProject
		case call.projectAssign != nil:
			return call.projectAssign.Project == leadProject
		case call.projectStart != nil:
			return call.projectStart.ExecutionNode == nil && call.projectStart.Project == leadProject
		case call.projectRead != nil && call.projectRead.Project != nil:
			return *call.projectRead.Project == leadProject
		default:
			return true
		}
	}
	var project protocol.ProjectID
	switch {
	case call.projectCreate != nil:
		project = call.projectCreate.Project
	case call.projectAssign != nil:
		project = call.projectAssign.Project
	case call.projectStart != nil && call.projectStart.Project != (protocol.ProjectID{}):
		project = call.projectStart.Project
	default:
		return true
	}
	mentioned := false
	for _, reference := range references {
		if reference.Target.Kind != "project_ref" {
			continue
		}
		mentioned = true
		switch id := reference.Target.Data.(type) {
		case *protocol.ProjectID:
			if id != nil && *id == project {
				return true
			}
		case protocol.ProjectID:
			if id == project {
				return true
			}
		}
	}
	return !mentioned
}

func (call scopedToolCall) projectPolicyTarget() (protocol.ProjectID, protocol.ProjectTaskOwnerSelection) {
	if call.projectCreate != nil {
		return call.projectCreate.Project, call.projectCreate.OwnerSelection()
	}
	if call.projectAssign != nil {
		return call.projectAssign.Project, call.projectAssign.OwnerSelection()
	}
	return call.projectStart.Project, protocol.ProjectTaskOwnerSelection{Team: call.projectStart.Team, Role: call.projectStart.Role}
}

func validProjectTaskRead(input protocol.ReadProjectTaskInput) bool {
	paged := input.Before != nil || input.Limit != nil
	if input.Project != nil {
		return *input.Project != (protocol.ProjectID{}) && input.Session == nil && input.Task == nil && !input.Work &&
			(input.Item == nil || *input.Item != 0 && !paged)
	}
	return input.Item == nil &&
		(input.Session == nil || !input.Work && input.Task == nil && *input.Session != (protocol.SessionID{}) && !paged) &&
		(input.Task == nil || *input.Task != (protocol.RequestID{}) && !paged)
}

func (h nodeModuleHost) executeProjectTask(ctx context.Context, inv *store.AgentInvocation, board moduleapi.ProjectTaskBoard, call *scopedToolCall) engine.ToolResult {
	source, parent := inv.Session.ID, inv.Run.Turn
	if call.projectCreate != nil || call.projectAssign != nil || call.projectRead != nil && call.projectRead.Project != nil {
		return h.executeProjectTaskBoard(ctx, source, parent, board, call)
	}
	node := h.node
	var result protocol.ProjectTaskProgress
	if call.projectRead != nil {
		var value any
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			switch input := *call.projectRead; {
			case input.Task != nil || input.Work:
				value, err = store.ReadProjectTaskWork(ctx, db, source, parent, input)
			case input.Session == nil:
				value, err = store.ListProjectTasks(ctx, db, source, parent, input)
			default:
				value, err = store.ReadProjectTask(ctx, db, source, parent, *input.Session)
			}
			return err
		})
		if err != nil {
			return workspaceToolFault(err)
		}
		return engine.ToolResult{Value: value}
	}
	if call.projectReport != nil {
		var value *protocol.ProjectTaskWork
		var changed bool
		var commit string
		if call.projectReport.State == protocol.ProjectTaskWorkSubmitted {
			// Long tasks have one delivery owner: settlement of the root turn.
			// An interim report must not trigger review before its checks finish.
			if inv.Message.LongTask && inv.ProjectTask != nil {
				return engine.ToolResult{Value: map[string]string{"status": "deferred", "detail": "Provide your final delivery summary in the final answer. The runtime will submit it when the turn ends."}}
			}
			commit = node.projectTaskDeliveryCommit(ctx, inv)
		}
		release := node.agent.LockPublication()
		err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			var events []protocol.Event
			var err error
			value, events, err = store.ReportProjectTaskWork(ctx, db, source, parent, *call.projectReport, commit, time.Now())
			if err != nil || len(events) == 0 || value == nil {
				return err
			}
			_, err = store.RecordEvents(ctx, db, node.ID(), events)
			changed = err == nil
			return err
		})
		release()
		if err != nil {
			return workspaceToolFault(err)
		}
		if changed && value != nil {
			obsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			handled := node.notifyProjectTaskWorkReported(obsCtx, *value)
			if !handled && (value.State == protocol.ProjectTaskWorkNeedsInput || value.State == protocol.ProjectTaskWorkSubmitted) {
				release := node.agent.LockPublication()
				_ = node.profile.Store.Node.Write(obsCtx, func(db *sql.Conn) error {
					notices, err := store.ProjectTaskReportNotice(obsCtx, db, *value, time.Now())
					if err != nil || len(notices) == 0 {
						return err
					}
					_, err = store.RecordEvents(obsCtx, db, node.ID(), notices)
					return err
				})
				release()
			}
			node.publish()
		}
		return engine.ToolResult{Value: value}
	}
	if call.projectStart == nil || call.approval == (protocol.ApprovalID{}) {
		return workspaceToolFault(permissionDenied())
	}
	// Forward only an explicitly selected root discussion policy. An executor
	// cannot fan it out again, or grant it by including extra tool arguments.
	longTask := inv.Message.LongTask && store.DiscussionOnly(inv.Session) && inv.ProjectTask == nil &&
		inv.Run.Continuation == nil && !inv.Run.Notice && inv.Session.Delegation == nil
	if input := call.projectStart; input.ExecutionNode != nil {
		var origin protocol.QueuedTurn
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			origin, err = store.ApprovedRoutedTaskTurn(ctx, db, source, parent, call.approval, call.request.ID, *input)
			return err
		})
		if err != nil {
			return workspaceToolFault(err)
		}
		draft := *input
		draft.SourceLongTask = longTask
		if draft.Task == nil {
			draft.Task = &call.request.ID
		}
		work, err := node.routeProjectTask(ctx, draft, &origin)
		if err != nil {
			return workspaceToolFault(err)
		}
		return engine.ToolResult{Value: protocol.ProjectTaskProgress{Session: *work.Session, Turn: *work.Turn, Project: work.Project, Worktree: work.Worktree, Source: source, SourceTurn: parent, Status: protocol.ConversationStatusQueued, Title: work.Title, Work: &work}}
	}
	if call.legacyTodo {
		var value protocol.ProjectTaskWork
		err := node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
			var events []protocol.Event
			var err error
			value, events, err = store.CreateProjectTodo(ctx, db, source, parent, call.approval, call.request.ID, *call.projectStart, time.Now())
			return events, err
		})
		if err != nil {
			return workspaceToolFault(err)
		}
		return engine.ToolResult{Value: value}
	}
	var changes []protocol.Event
	boardCtx := ctx
	var releaseCard func()
	defer func() {
		if releaseCard != nil {
			releaseCard()
		}
	}()
	err := node.withTaskWorktree(ctx, *call.projectStart, func(startCtx context.Context, preparation error) (protocol.WorktreeID, error) {
		if preparation != nil {
			return protocol.WorktreeID{}, preparation
		}
		publication := node.agent.LockPublication()
		defer publication()
		err := node.profile.Store.Node.Write(startCtx, func(db *sql.Conn) error {
			resolve := func() (protocol.RequestID, error) {
				key, err := h.checkProjectTaskBoardStart(startCtx, db, source, parent, board, *call.projectStart)
				guard, ok := board.(moduleapi.ProjectTaskBoardStartGuard)
				if err != nil || !ok || call.projectStart.Item == nil || releaseCard != nil {
					return key, err
				}
				scope := moduleapi.ProjectTaskBoardScope{Node: node.ID(), ProfileDir: node.profile.Ownership.Path, Project: call.projectStart.Project}
				boardCtx, releaseCard, err = guard.GuardCardStart(ctx, scope, *call.projectStart.Item)
				if err != nil {
					return protocol.RequestID{}, err
				}
				return h.checkProjectTaskBoardStart(boardCtx, db, source, parent, board, *call.projectStart)
			}
			var err error
			if longTask {
				startCtx = store.WithLongTaskDispatch(startCtx)
			}
			result, changes, err = store.StartProjectTaskBound(startCtx, db, node.ID(), node.profile.Ownership.Path, source, parent, call.approval, call.request.ID, *call.projectStart, resolve)
			if err != nil {
				return err
			}
			changes = store.TaskWorktreeRegistrationEvents(startCtx, result.Worktree, changes)
			_, err = store.RecordEvents(startCtx, db, node.ID(), changes)
			return err
		})
		if err == nil && len(changes) != 0 {
			node.conversationEvents(changes)
		}
		return result.Worktree, err
	})
	if err != nil {
		return workspaceToolFault(err)
	}
	if len(changes) != 0 {
		// Always publish and wake the committed execution session, even if
		// board binding fails, while letting BindCardStart complete first so
		// board subscribers see the bound WorkID before importing Node work.
		defer func() {
			node.publish()
			node.agent.Committed()
		}()
	}
	if board != nil && result.Work != nil {
		scope := moduleapi.ProjectTaskBoardScope{Node: node.ID(), ProfileDir: node.profile.Ownership.Path, Project: result.Project}
		bindCtx, cancel := context.WithTimeout(context.WithoutCancel(boardCtx), 10*time.Second)
		defer cancel()
		var changed bool
		var bindErr error
		if item := call.projectStart.Item; item != nil {
			if starter, ok := board.(moduleapi.ProjectTaskBoardStarter); ok {
				changed, bindErr = starter.BindCardStart(bindCtx, scope, *item, *call.projectStart.Revision, *result.Work)
				if bindErr == nil {
					result.Item = *item
				}
			}
		} else if itemRecorder, ok := board.(moduleapi.ProjectTaskBoardItemRecorder); ok {
			var itemID uint64
			itemID, changed, bindErr = itemRecorder.RecordStartedWorkItem(bindCtx, scope, *result.Work)
			if bindErr == nil && itemID != 0 {
				result.Item = itemID
			}
		} else if recorder, ok := board.(moduleapi.ProjectTaskBoardRecorder); ok {
			changed, bindErr = recorder.RecordStartedWork(bindCtx, scope, *result.Work)
		}
		if bindErr != nil {
			if len(changes) != 0 {
				return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "task execution started (session " + result.Session.String() + ", work " + result.Work.ID.String() + ") but board card binding failed: " + bindErr.Error()})
			}
			return workspaceToolFault(bindErr)
		}
		if len(changes) == 0 && changed {
			_ = node.publishWrite(bindCtx, func(*sql.Conn) ([]protocol.Event, error) {
				return []protocol.Event{{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{}}}, nil
			})
		}
	}
	return engine.ToolResult{Value: result}
}

func (h nodeModuleHost) checkProjectTaskBoardStart(ctx context.Context, db *sql.Conn, source protocol.SessionID, turn protocol.TurnID, board moduleapi.ProjectTaskBoard, input protocol.StartProjectTaskInput) (protocol.RequestID, error) {
	if input.Item != nil {
		starter, ok := board.(moduleapi.ProjectTaskBoardStarter)
		if !ok {
			return protocol.RequestID{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "starting a task by board item requires a task board"}
		}
		scope := moduleapi.ProjectTaskBoardScope{Node: h.node.ID(), ProfileDir: h.node.profile.Ownership.Path, Project: input.Project}
		return starter.CheckCardStart(ctx, scope, *input.Item, *input.Revision, input.Task)
	}
	if board == nil || input.Task == nil {
		return protocol.RequestID{}, nil
	}
	// Older Bot todos are already tracked by Node; keep their source-scoped
	// starts working. A new WorkID must come from a card in this project.
	_, err := store.ReadProjectTaskWork(ctx, db, source, turn, protocol.ReadProjectTaskInput{Task: input.Task})
	if err == nil {
		return *input.Task, nil
	}
	if failure, ok := errors.AsType[*protocol.Fault](err); !ok || failure.Code != protocol.ErrorCodePermissionDenied {
		return protocol.RequestID{}, err
	}
	known, err := board.CheckStart(ctx, moduleapi.ProjectTaskBoardScope{Node: h.node.ID(), ProfileDir: h.node.profile.Ownership.Path, Project: input.Project}, *input.Task)
	if err == nil && !known {
		err = &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "task ID is unavailable; read the task before starting it"}
	}
	if err != nil {
		return protocol.RequestID{}, err
	}
	return *input.Task, nil
}

func (h nodeModuleHost) executeProjectTaskBoard(ctx context.Context, source protocol.SessionID, turn protocol.TurnID, board moduleapi.ProjectTaskBoard, call *scopedToolCall) engine.ToolResult {
	if board == nil {
		return workspaceToolFault(permissionDenied())
	}
	scope := moduleapi.ProjectTaskBoardScope{Node: h.node.ID(), ProfileDir: h.node.profile.Ownership.Path}
	var owner *protocol.ProjectTaskOwnerSelection
	switch {
	case call.projectCreate != nil:
		scope.Project, owner = call.projectCreate.Project, new(call.projectCreate.OwnerSelection())
	case call.projectAssign != nil:
		scope.Project, owner = call.projectAssign.Project, new(call.projectAssign.OwnerSelection())
	default:
		scope.Project = *call.projectRead.Project
	}
	var release func()
	if owner != nil {
		// Keep project and recipient authorization current through the board
		// write, ordered with ordinary project/role configuration commits.
		release = h.node.agent.LockPublication()
		defer func() {
			if release != nil {
				release()
			}
		}()
	}
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if call.projectPolicy {
			if err := store.CheckProjectTaskBoardApproval(ctx, db, turn, call.approval, call.request, call.projectCreate, call.projectAssign); err != nil {
				return err
			}
		}
		ctx, err := store.AuthorizeProjectTaskBoard(ctx, db, source, turn, scope.Project, owner, call.projectAssign != nil)
		if err != nil || owner != nil {
			return err
		}
		teams, err := store.ReadTeams(ctx, db)
		if err != nil {
			return err
		}
		roles, err := store.ReadRoles(ctx, db)
		if err != nil {
			return err
		}
		scope.Teams = make([]moduleapi.ProjectTaskOwnerChoice, len(teams))
		for i, team := range teams {
			scope.Teams[i] = moduleapi.ProjectTaskOwnerChoice{ID: team.ID.String(), Name: team.Name, Revision: team.Revision}
		}
		scope.Roles = make([]moduleapi.ProjectTaskOwnerChoice, len(roles))
		for i, role := range roles {
			scope.Roles[i] = moduleapi.ProjectTaskOwnerChoice{ID: role.ID.String(), Name: role.Name, Revision: role.Revision}
		}
		return nil
	})
	if err != nil {
		return workspaceToolFault(err)
	}
	if err := ctx.Err(); err != nil {
		return workspaceToolFault(err)
	}
	var value any
	switch {
	case call.projectCreate != nil:
		value, err = board.CreateTodo(ctx, scope, *call.projectCreate)
	case call.projectAssign != nil:
		value, err = board.AssignOwner(ctx, scope, *call.projectAssign)
	default:
		value, err = board.ReadProject(ctx, scope, *call.projectRead)
	}
	if err != nil {
		return workspaceToolFault(err)
	}
	if release != nil {
		// Release the publication lock before publishWrite acquires it
		// to record and broadcast the board invalidation event.
		release()
		release = nil
		if observer, ok := board.(moduleapi.ProjectTaskBoardWriteObserver); ok {
			var previous uint64
			if call.projectAssign != nil {
				previous = call.projectAssign.Revision
			}
			observer.AfterProjectTaskBoardWrite(context.WithoutCancel(ctx), value, previous)
		}
		_ = h.node.publishWrite(context.WithoutCancel(ctx), func(*sql.Conn) ([]protocol.Event, error) {
			return []protocol.Event{{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{}}}, nil
		})
	}
	return engine.ToolResult{Value: value}
}

func (node *Node) publishWrite(ctx context.Context, update func(*sql.Conn) ([]protocol.Event, error)) error {
	changed, err := node.writeEvents(ctx, update)
	if err == nil && changed {
		node.publish()
	}
	return err
}

func (node *Node) writeEvents(ctx context.Context, update func(*sql.Conn) ([]protocol.Event, error)) (bool, error) {
	release := node.agent.LockPublication()
	defer release()
	var changed bool
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		events, err := update(db)
		if err != nil || len(events) == 0 {
			return err
		}
		_, err = store.RecordEvents(ctx, db, node.ID(), events)
		changed = err == nil
		return err
	})
	return changed, err
}
