package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	ExternalRef       = protocol.ExternalRef
	TaskFeedbackKind  = protocol.TaskFeedbackKind
	TaskFeedbackEvent = protocol.TaskFeedbackEvent
)

const (
	TaskFeedbackAssigned      = protocol.TaskFeedbackAssigned
	TaskFeedbackStarted       = protocol.TaskFeedbackStarted
	TaskFeedbackStartFailed   = protocol.TaskFeedbackStartFailed
	TaskFeedbackProgress      = protocol.TaskFeedbackProgress
	TaskFeedbackNeedsInput    = protocol.TaskFeedbackNeedsInput
	TaskFeedbackNeedsApproval = protocol.TaskFeedbackNeedsApproval
	TaskFeedbackDelivered     = protocol.TaskFeedbackDelivered
	TaskFeedbackLateDelivery  = protocol.TaskFeedbackLateDelivery
	TaskFeedbackAccepted      = protocol.TaskFeedbackAccepted
	TaskFeedbackReturned      = protocol.TaskFeedbackReturned
)
