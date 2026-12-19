package api

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

type (
	ProjectTaskWorkPublisher  = moduleapi.ProjectTaskWorkPublisher
	ProjectTaskFollowUpHost   = moduleapi.ProjectTaskFollowUpHost
	ProjectTaskStopHost       = moduleapi.ProjectTaskStopHost
	WorkSourcePlugin          = moduleapi.WorkSourcePlugin
	PluginWebSocketSpec       = moduleapi.PluginWebSocketSpec
	PluginWebSocketStatus     = moduleapi.PluginWebSocketStatus
	WorkSourcePluginHost      = moduleapi.WorkSourcePluginHost
	TurnCompletionEvent       = moduleapi.TurnCompletionEvent
	TurnCompletionObserver    = moduleapi.TurnCompletionObserver
	ProjectOutputEvent        = moduleapi.ProjectOutputEvent
	ProjectOutputObserver     = moduleapi.ProjectOutputObserver
	SessionTranscriptEntry    = moduleapi.SessionTranscriptEntry
	SessionTranscriptHost     = moduleapi.SessionTranscriptHost
	SessionArtifactHost       = moduleapi.SessionArtifactHost
	ProjectTaskTranscriptHost = moduleapi.ProjectTaskTranscriptHost
	PendingSessionApproval    = moduleapi.PendingSessionApproval
	SessionApprovalHost       = moduleapi.SessionApprovalHost
	ApprovalPendingEvent      = moduleapi.ApprovalPendingEvent
	ApprovalPendingObserver   = moduleapi.ApprovalPendingObserver
	ConversationModeInfo      = moduleapi.ConversationModeInfo
	ConversationModeHost      = moduleapi.ConversationModeHost
	WorkspaceCommandHost      = moduleapi.WorkspaceCommandHost
	WorkspaceRequestHost      = moduleapi.WorkspaceRequestHost
	WorkDeliveryEvent         = moduleapi.WorkDeliveryEvent
	RawEvent                  = moduleapi.RawEvent
	EventOption               = moduleapi.EventOption
	EventBus                  = moduleapi.EventBus
)

const (
	EventTurnCompleted      = moduleapi.EventTurnCompleted
	EventChannelWSStatus    = moduleapi.EventChannelWSStatus
	EventWorkDeliveryQueued = moduleapi.EventWorkDeliveryQueued
)

var (
	NewEventBus  = moduleapi.NewEventBus
	ListenerName = moduleapi.ListenerName
	Priority     = moduleapi.Priority
	Isolate      = moduleapi.Isolate
)
