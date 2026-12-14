package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
)

// DiscussionDocumentProvider supplies only the current Bot conversation's
// document tools, without capturing the general module or package catalogs.
type DiscussionDocumentProvider interface {
	DiscussionDocumentTools(context.Context, Host, *contract.AgentInvocation) ([]toolapi.Tool, error)
}
