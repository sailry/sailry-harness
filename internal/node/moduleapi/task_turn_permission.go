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
