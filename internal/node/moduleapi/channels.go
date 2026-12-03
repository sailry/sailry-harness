package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// TaskEventSink receives canonical, deduplicated task feedback events from Node
// modules (for example local notifications, Feishu bot cards, or issue syncers).
type TaskEventSink interface {
	EmitTaskFeedback(ctx context.Context, event protocol.TaskFeedbackEvent) error
}

// ChannelAdapter reserves the clean Node-side integration boundary for future
// third-party chat/issue bots (Feishu, GitHub Issues, Linear, Jira) without
// coupling core task state machines to any external transport.
type ChannelAdapter interface {
	TaskEventSink
	Provider() string
}

// ProjectTaskWorkObserver is an optional interface a profile ModuleService may
// implement to observe committed task starts, progress, questions, deliveries
// and failures, including automatic and owner-directed Squad transitions.
// Startup recovery may replay the same owner's Work ID and revision. Callbacks
// run under the work owner after the transaction commits. Returning true
// indicates the observer owns publishing any local durable notification for the
// report, suppressing Harness's generic fallback notice.
type ProjectTaskWorkObserver interface {
	OnProjectTaskWorkReported(ctx context.Context, work protocol.ProjectTaskWork) bool
}
