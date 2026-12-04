package store

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ConfigureWorkspaceApproval applies the captured native operation's source
// permission policy before its approval is committed and shown to controllers.
func ConfigureWorkspaceApproval(ctx context.Context, db *sql.Conn, turn protocol.TurnID, value protocol.ConversationApproval, operation protocol.ToolOperation, command protocol.Command, changes *protocol.ChangePreview) (protocol.ConversationApproval, error) {
	capture, err := readTurnCapture(ctx, db, turn)
	if err != nil {
		return value, err
	}
	if operation == protocol.ToolOperationWriteArtifact {
		// An artifact is stored with its own conversation, so every mode and
		// permission level writes it without a prompt, a planning turn too.
		return storageApproval(ctx, db, value)
	}
	if capture.Config.Mode == protocol.WorkModePlan {
		if operation == protocol.ToolOperationRunCommand {
			input := command.Data.(*protocol.CommandRunCommandPayload)
			sandbox, err := ReadSandboxSettings(ctx, db)
			if err != nil {
				return value, err
			}
			if err := CheckPlanRunCommand(*input, process.SandboxSupported(), sandbox.Enabled); err != nil {
				return value, err
			}
			access := input.Access
			value.Access = &access
			value.State = protocol.ConversationApprovalStateApproved
			value.Source = protocol.ConversationApprovalSourceSandbox
			value.CanRemember = false
			value.Prefix = nil
			value.Choice = nil
			if err = putApproval(ctx, db, value); err != nil {
				return value, err
			}
			return value, nil
		}
		return value, fault(protocol.ErrorCodePermissionDenied, "planning turns cannot authorize tools with side effects")
	}
	value.Changes = changes
	supported := process.SandboxSupported()
	if operation == protocol.ToolOperationRunCommand {
		input := command.Data.(*protocol.CommandRunCommandPayload)
		access := input.Access
		value.Access = &access
		if supported && access == protocol.ProcessAccessWorkspace {
			value.Source = protocol.ConversationApprovalSourceSandbox
			value.State = protocol.ConversationApprovalStateApproved
			value.CanRemember = false
			value.Prefix = nil
		} else if supported && access == protocol.ProcessAccessUnrestricted && capture.Config.Permission != protocol.PermissionFull {
			sandbox, err := ReadSandboxSettings(ctx, db)
			if err != nil {
				return value, err
			}
			// With the sandbox on, an unrestricted command leaves it: the user
			// decides each one and no rule answers for them. With the sandbox
			// off there is nothing to leave, so the command is an ordinary
			// approval and keeps its session and prefix rules.
			if sandbox.Enabled {
				value.Source = protocol.ConversationApprovalSourceUser
				value.State = protocol.ConversationApprovalStatePending
				value.CanRemember = false
				value.Prefix = nil
				value.Choice = nil
			}
		}
	} else if supported && (operation == protocol.ToolOperationStopCommand || operation == protocol.ToolOperationWriteCommand) &&
		value.Access != nil && *value.Access == protocol.ProcessAccessWorkspace {
		// The process service supplied an access capture for this tool's
		// live command. Execution must use the same process.
		value.Source = protocol.ConversationApprovalSourceSandbox
		value.State = protocol.ConversationApprovalStateApproved
		value.CanRemember = false
		value.Prefix = nil
		value.Choice = nil
	} else if operation == protocol.ToolOperationSetValue || operation == protocol.ToolOperationDeleteValue || operation == protocol.ToolOperationStorageTransaction {
		// A plugin writes only its own namespace, so the write is authorized
		// by the storage scope instead of a user prompt.
		return storageApproval(ctx, db, value)
	} else if capture.Config.Permission == protocol.PermissionProject || capture.Config.Permission == protocol.PermissionSmart {
		switch operation {
		case protocol.ToolOperationWriteFile, protocol.ToolOperationEditFile, protocol.ToolOperationEditNotebook, protocol.ToolOperationDeleteFile, protocol.ToolOperationMoveFile, protocol.ToolOperationApplyChanges, protocol.ToolOperationCreateDirectory:
			value.Source = protocol.ConversationApprovalSourceProject
			value.State = protocol.ConversationApprovalStateApproved
			value.CanRemember = false
			value.Prefix = nil
		}
	}
	if err = putApproval(ctx, db, value); err != nil {
		return value, err
	}
	return value, nil
}

// storageApproval settles an approval by the scope its write is confined to.
func storageApproval(ctx context.Context, db *sql.Conn, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
	value.Source = protocol.ConversationApprovalSourceStorage
	value.State = protocol.ConversationApprovalStateApproved
	value.CanRemember = false
	value.Prefix = nil
	value.Choice = nil
	return value, putApproval(ctx, db, value)
}

// ApprovedWorkspaceRequest keeps the exact durable identity already claimed by
// the loop; preparing an effect never creates another request after approval.
func ApprovedWorkspaceRequest(ctx context.Context, db *sql.Conn, turn protocol.TurnID, approval protocol.ApprovalID, request protocol.Request) error {
	if err := admittedToolRequest(ctx, db, turn, approval, request); err != nil {
		return err
	}
	if scope, err := readDiscussionTurnScope(ctx, db, turn); err != nil {
		return err
	} else if scope.restricted() && !FullConversationDiscussion(ctx, &scope.association) {
		return fault(protocol.ErrorCodePermissionDenied, "a discussion cannot execute workspace tools")
	}
	return nil
}

// Independent dispatch shares the one-time request identity check, not the
// authority to execute a workspace tool inside a group discussion.
func admittedToolRequest(ctx context.Context, db *sql.Conn, turn protocol.TurnID, approval protocol.ApprovalID, request protocol.Request) error {
	run, err := activeAgentRun(ctx, db, turn)
	if err != nil {
		return err
	}
	value, err := ReadApproval(ctx, db, approval)
	if err != nil {
		return err
	}
	if value.Turn != turn || value.Session != run.Session || value.State != protocol.ConversationApprovalStateApproved {
		return fault(protocol.ErrorCodePermissionDenied, "tool approval is unavailable")
	}
	var claimed bool
	var id string
	if err = db.QueryRowContext(ctx, "SELECT request,claimed FROM agent_approvals WHERE id=?1", approval.String()).Scan(&id, &claimed); err != nil {
		return err
	}
	if !claimed || id != request.ID.String() {
		return fault(protocol.ErrorCodePermissionDenied, "tool operation differs from its admitted approval")
	}
	input, command := request.Command.Data.(*protocol.CommandRunCommandPayload)
	if command && input.Turn != turn {
		return fault(protocol.ErrorCodePermissionDenied, "prepared command turn differs from approval")
	}
	if command && (value.Access == nil || *value.Access != input.Access) {
		return fault(protocol.ErrorCodePermissionDenied, "prepared command access differs from approval")
	}
	// A prefix answers for the command that runs. A handler script prepares
	// that command from the model's arguments, which the rule was matched on.
	if value.Choice != nil && value.Choice.Kind == "prefix" {
		prefix, valid := value.Choice.Data.(*string)
		if !command || !valid || !approvalPrefixMatches(input.Command, *prefix) {
			return fault(protocol.ErrorCodePermissionDenied, "prepared command is outside the approved prefix")
		}
	}
	return nil
}
