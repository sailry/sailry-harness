package node

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

type (
	ProjectTaskWorkPublisher = moduleapi.ProjectTaskWorkPublisher
	WorkSourcePlugin         = moduleapi.WorkSourcePlugin
	PluginWebSocketSpec      = moduleapi.PluginWebSocketSpec
	PluginWebSocketStatus    = moduleapi.PluginWebSocketStatus
	WorkSourcePluginHost     = moduleapi.WorkSourcePluginHost
	TurnCompletionEvent      = moduleapi.TurnCompletionEvent
	TurnCompletionObserver   = moduleapi.TurnCompletionObserver
	PendingSessionApproval   = moduleapi.PendingSessionApproval
	SessionApprovalHost      = moduleapi.SessionApprovalHost
	ApprovalPendingEvent     = moduleapi.ApprovalPendingEvent
	ApprovalPendingObserver  = moduleapi.ApprovalPendingObserver
	ConversationModeInfo     = moduleapi.ConversationModeInfo
	ConversationModeHost     = moduleapi.ConversationModeHost
	WorkDeliveryEvent        = moduleapi.WorkDeliveryEvent
	RawEvent                 = moduleapi.RawEvent
	EventOption              = moduleapi.EventOption
	EventBus                 = moduleapi.EventBus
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
