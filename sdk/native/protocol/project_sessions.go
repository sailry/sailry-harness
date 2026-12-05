package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

// Aliases a native module needs to read project conversations and to scope
// its own records by visibility like projects.
type (
	ActivitySummary            = protocol.ActivitySummary
	ActivityPreview            = protocol.ActivityPreview
	CommandReadActivityPayload = protocol.CommandReadActivityPayload
	ActivityWaiting            = protocol.ActivityWaiting
	ConversationRun            = protocol.ConversationRun
	ConversationStatus         = protocol.ConversationStatus
	ProjectVisibility          = protocol.ProjectVisibility
)

const (
	ActivityWaitingApproval       = protocol.ActivityWaitingApproval
	ActivityWaitingInput          = protocol.ActivityWaitingInput
	ConversationStatusCancelled   = protocol.ConversationStatusCancelled
	ConversationStatusCompleted   = protocol.ConversationStatusCompleted
	ConversationStatusContinued   = protocol.ConversationStatusContinued
	ConversationStatusFailed      = protocol.ConversationStatusFailed
	ConversationStatusInterrupted = protocol.ConversationStatusInterrupted
	ProjectVisibilityPrivate      = protocol.ProjectVisibilityPrivate
	ProjectVisibilityShared       = protocol.ProjectVisibilityShared
)
