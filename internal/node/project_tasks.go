package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (call *scopedToolCall) projectTask(op protocol.ToolOperation, args json.RawMessage) error {
	switch op {
	case protocol.ToolOperationStartProjectTask, protocol.ToolOperationCreateProjectTodo:
		var input protocol.StartProjectTaskInput
		if err := protocol.DecodeObject(args, &input, []string{"message"}, true); err == nil &&
			(input.Project != (protocol.ProjectID{}) || op == protocol.ToolOperationCreateProjectTodo && input.Worktree == nil) {
			call.projectStart = &input
			return nil
		}
	case protocol.ToolOperationReadProjectTask:
		var input protocol.ReadProjectTaskInput
		if err := protocol.DecodeObject(args, &input, nil, true); err == nil &&
			(input.Session == nil || !input.Work && input.Task == nil && *input.Session != (protocol.SessionID{}) && input.Before == nil && input.Limit == nil) &&
			(input.Task == nil || *input.Task != (protocol.RequestID{}) && input.Before == nil && input.Limit == nil) {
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

func (h nodeModuleHost) executeProjectTask(ctx context.Context, source protocol.SessionID, parent protocol.TurnID, op protocol.ToolOperation, call *scopedToolCall) engine.ToolResult {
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
		err := node.updateProjectTaskWork(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
			var events []protocol.Event
			var err error
			value, events, err = store.ReportProjectTaskWork(ctx, db, source, parent, *call.projectReport, time.Now())
			return events, err
		})
		if err != nil {
			return workspaceToolFault(err)
		}
		return engine.ToolResult{Value: value}
	}
	if call.projectStart == nil || call.approval == (protocol.ApprovalID{}) {
		return workspaceToolFault(permissionDenied())
	}
	if op == protocol.ToolOperationCreateProjectTodo {
		var value protocol.ProjectTaskWork
		err := node.updateProjectTaskWork(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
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

	publication := node.agent.LockPublication()
	var changes []protocol.Event
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		result, changes, err = store.StartProjectTask(ctx, db, node.ID(), node.profile.Ownership.Path, source, parent, call.approval, call.request.ID, *call.projectStart)
		if err != nil {
			return err
		}
		_, err = store.RecordEvents(ctx, db, node.ID(), changes)
		return err
	})
	if err == nil && len(changes) != 0 {
		node.conversationEvents(changes)
	}
	publication()
	if err != nil {
		return workspaceToolFault(err)
	}
	if len(changes) != 0 {
		node.publish()
		node.agent.Committed()
	}
	return engine.ToolResult{Value: result}
}

func (node *Node) updateProjectTaskWork(ctx context.Context, update func(*sql.Conn) ([]protocol.Event, error)) error {
	release := node.agent.LockPublication()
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
	release()
	if err == nil && changed {
		node.publish()
	}
	return err
}
