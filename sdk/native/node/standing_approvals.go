package node

import "github.com/sailry/sailry-harness/internal/protocol"

// Read-only standing approval aliases for native Node modules.
//
// Modules inspect active user-created grants scoped to their own module ID via
// Host.ListStandingApprovals(ctx, project). Modules can never create or revoke
// standing approval grants.
type (
	StandingApprovalID    = protocol.StandingApprovalID
	StandingApprovalScope = protocol.StandingApprovalScope
	StandingApproval      = protocol.StandingApproval
)
