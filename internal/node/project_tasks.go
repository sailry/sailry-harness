package node

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (call *scopedToolCall) projectTask(op protocol.ToolOperation, args json.RawMessage) error {
	if op == protocol.ToolOperationStartProjectTask {
		var input protocol.StartProjectTaskInput
		if err := protocol.DecodeObject(args, &input, []string{"project", "message"}, true); err == nil && input.Project != (protocol.ProjectID{}) {
			call.projectStart = &input
			return nil
		}
	} else {
		var input protocol.ReadProjectTaskInput
		if err := protocol.DecodeObject(args, &input, nil, true); err == nil &&
			(input.Session == nil || *input.Session != (protocol.SessionID{}) && input.Before == nil && input.Limit == nil) {
			call.projectRead = &input
			return nil
		}
	}
	return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid project task arguments"}
}

func (h nodeModuleHost) executeProjectTask(ctx context.Context, source protocol.SessionID, parent protocol.TurnID, call *scopedToolCall) engine.ToolResult {
	node := h.node
	var result protocol.ProjectTaskProgress
	if call.projectRead != nil {
		var value any
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			if call.projectRead.Session == nil {
				value, err = store.ListProjectTasks(ctx, db, source, parent, *call.projectRead)
			} else {
				value, err = store.ReadProjectTask(ctx, db, source, parent, *call.projectRead.Session)
			}
			return err
		})
		if err != nil {
			return workspaceToolFault(err)
		}
		return engine.ToolResult{Value: value}
	}
	if call.projectStart == nil || call.approval == (protocol.ApprovalID{}) {
		return workspaceToolFault(permissionDenied())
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
