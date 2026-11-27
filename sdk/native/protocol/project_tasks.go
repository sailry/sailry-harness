package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	StartProjectTaskInput = protocol.StartProjectTaskInput
	ReadProjectTaskInput  = protocol.ReadProjectTaskInput
	ProjectTaskProgress   = protocol.ProjectTaskProgress
	ProjectTaskPage       = protocol.ProjectTaskPage
)

const (
	ToolOperationStartProjectTask = protocol.ToolOperationStartProjectTask
	ToolOperationReadProjectTask  = protocol.ToolOperationReadProjectTask
)
