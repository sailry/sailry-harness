package moduleapi

import (
	"context"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// IsolatedProjectTaskFollowUpHost never puts the correction into a peer's ordinary queue.
type IsolatedProjectTaskFollowUpHost interface {
	CheckProjectTaskFollowUp(context.Context, protocol.RequestID, uint64) error
	SubmitIsolatedProjectTaskFollowUp(context.Context, protocol.RequestID, uint64, string) (protocol.TurnID, error)
}

// ProjectTaskFollowUpPermissionProvider resolves the controlling module's live Bot ceiling for this exact delivery. Missing or ambiguous authority must return an error.
type ProjectTaskFollowUpPermissionProvider interface {
	ProjectTaskFollowUpPermission(context.Context, Host, protocol.RequestID, uint64, protocol.SessionID) (protocol.Permission, error)
}
