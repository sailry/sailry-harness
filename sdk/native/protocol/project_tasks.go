package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	StartProjectTaskInput       = protocol.StartProjectTaskInput
	CreateProjectTodoInput      = protocol.CreateProjectTodoInput
	AssignProjectTaskOwnerInput = protocol.AssignProjectTaskOwnerInput
	ProjectTaskOwnerSelection   = protocol.ProjectTaskOwnerSelection
	ReadProjectTaskInput        = protocol.ReadProjectTaskInput
	ProjectTaskProgress         = protocol.ProjectTaskProgress
	ProjectTaskPage             = protocol.ProjectTaskPage
	ListProjectTaskWorkInput    = protocol.ListProjectTaskWorkInput
	ProjectTaskWork             = protocol.ProjectTaskWork
	ProjectTaskWorkState        = protocol.ProjectTaskWorkState
	ProjectTaskWorkPage         = protocol.ProjectTaskWorkPage
	TeamSelection               = protocol.TeamSelection
	RoleReference               = protocol.RoleReference
	TurnID                      = protocol.TurnID
	CommandStopTurnPayload      = protocol.CommandStopTurnPayload
)

const (
	ToolOperationStartProjectTask       = protocol.ToolOperationStartProjectTask
	ToolOperationReadProjectTask        = protocol.ToolOperationReadProjectTask
	ToolOperationCreateProjectTodo      = protocol.ToolOperationCreateProjectTodo
	ToolOperationAssignProjectTaskOwner = protocol.ToolOperationAssignProjectTaskOwner
	ToolOperationReportProjectTask      = protocol.ToolOperationReportProjectTask

	ProjectTaskWorkTodo       = protocol.ProjectTaskWorkTodo
	ProjectTaskWorkQueued     = protocol.ProjectTaskWorkQueued
	ProjectTaskWorkInProgress = protocol.ProjectTaskWorkInProgress
	ProjectTaskWorkNeedsInput = protocol.ProjectTaskWorkNeedsInput
	ProjectTaskWorkSubmitted  = protocol.ProjectTaskWorkSubmitted
)
