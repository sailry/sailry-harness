package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	ApprovalID                         = protocol.ApprovalID
	ConversationDecision               = protocol.ConversationDecision
	ProjectTaskProposal                = protocol.ProjectTaskProposal
	StartProjectTaskInput              = protocol.StartProjectTaskInput
	CreateProjectTodoInput             = protocol.CreateProjectTodoInput
	AssignProjectTaskOwnerInput        = protocol.AssignProjectTaskOwnerInput
	ProjectTaskOwnerSelection          = protocol.ProjectTaskOwnerSelection
	ReadProjectTaskInput               = protocol.ReadProjectTaskInput
	ProjectTaskProgress                = protocol.ProjectTaskProgress
	ProjectTaskPage                    = protocol.ProjectTaskPage
	ListProjectTaskWorkInput           = protocol.ListProjectTaskWorkInput
	ProjectTaskWork                    = protocol.ProjectTaskWork
	ProjectTaskWorkState               = protocol.ProjectTaskWorkState
	ProjectTaskWorkPage                = protocol.ProjectTaskWorkPage
	Event                              = protocol.Event
	EventProjectTaskWorkChangedPayload = protocol.EventProjectTaskWorkChangedPayload
	NotificationDraft                  = protocol.NotificationDraft
	NotificationNotice                 = protocol.NotificationNotice
	NotificationKind                   = protocol.NotificationKind
	NotificationPresentation           = protocol.NotificationPresentation
	NotificationTarget                 = protocol.NotificationTarget
	TurnOrigin                         = protocol.TurnOrigin
	TeamSelection                      = protocol.TeamSelection
	RoleReference                      = protocol.RoleReference
	RoleProfile                        = protocol.RoleProfile
	RoleModel                          = protocol.RoleModel
	User                               = protocol.User
	TurnID                             = protocol.TurnID
	CommandStopTurnPayload             = protocol.CommandStopTurnPayload
)

const (
	NotificationKindInfo    = protocol.NotificationKindInfo
	NotificationKindSuccess = protocol.NotificationKindSuccess
	NotificationKindWarning = protocol.NotificationKindWarning
	NotificationKindError   = protocol.NotificationKindError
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
	ProjectTaskWorkFailed     = protocol.ProjectTaskWorkFailed
)
