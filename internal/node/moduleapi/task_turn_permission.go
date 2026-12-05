package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// TaskTurnPermissionHost admits a single execution turn under the project-work
// provider's current policy. Its ModelContextForTurn must revalidate that policy
// before execution. Neither admission nor revalidation changes the session.
type TaskTurnPermissionHost interface {
	QueueModuleTurnWithPermission(context.Context, ModuleTurn, protocol.Permission) (protocol.TurnID, error)
}

// TaskTurnGuidanceHost delivers mid-flight steering guidance to a currently
// running task execution session (or queues a follow-up turn if it just went
// idle), bounded by the project-work provider's permission ceiling.
type TaskTurnGuidanceHost interface {
	GuideModuleTurnWithPermission(context.Context, ModuleTurn, protocol.Permission) (turn protocol.TurnID, guided bool, err error)
}
