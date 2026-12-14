// Package runtime is the transport-independent boundary of a conversation.
// Implementations own their history and tool execution. A host selects one
// runtime for the lifetime of a session, never two loops for the same turn.
package runtime

import (
	"context"
	"encoding/json"
)

// Request addresses a single turn. An empty Model asks the selected runtime
// to use its configured default, if any.
type Request struct{ SessionID, Text, Model string }

const (
	Text   = "text"
	Tool   = "tool"
	Done   = "done"
	Update = "update"
)

// Event is delivered in turn order. A successful Run ends with a Done event.
// Data is optional structured detail owned by this event.
type Event struct {
	Kind, Text, ID, Name, Status string
	Data                         json.RawMessage
}

// Emit returns an error to interrupt delivery. Implementations stop the turn
// on an emit error. Consumers should not block on their runtime's Close.
type Emit func(Event) error

// Runtime runs one blocking turn. Cancel the context to interrupt the turn.
// Close releases all sessions and is safe to call more than once.
type Runtime interface {
	Run(context.Context, Request, Emit) error
	Close() error
}
