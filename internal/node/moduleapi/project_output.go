package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProjectOutputEvent identifies generated media or explicitly delivered files.
// Paths are project-relative references, not attachments or file contents.
type ProjectOutputEvent struct {
	Project protocol.ProjectID
	Session protocol.SessionID
	Paths   []string
	// StartedMs is the Node's run start, or zero if unavailable.
	StartedMs int64
	// Route is the sending window's optional hint, not an @ reference.
	Route *protocol.ProjectOutputRoute
	// Entities are explicit same-project @ identifiers from this input only.
	// Display text and summaries are deliberately omitted.
	Entities []protocol.ConversationReferenceTargetEntityPayload
}

// ProjectOutputObserver is an optional native module hook. Observers must check
// the session's current destination before recording any references.
type ProjectOutputObserver interface {
	OnProjectOutput(ctx context.Context, host Host, event ProjectOutputEvent)
}
