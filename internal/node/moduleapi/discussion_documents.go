package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
)

// DiscussionDocumentProvider supplies only the current Bot conversation's
// document tools, without capturing the general module or package catalogs.
type DiscussionDocumentProvider interface {
	DiscussionDocumentTools(context.Context, Host, *store.AgentInvocation) ([]engine.Tool, error)
}
