package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var _ moduleapi.TaskTurnPermissionHost = nodeModuleHost{}

func (h nodeModuleHost) QueueModuleTurnWithPermission(ctx context.Context, req moduleapi.ModuleTurn, permission protocol.Permission) (protocol.TurnID, error) {
	if !h.projectWorkPolicy {
		return protocol.TurnID{}, permissionDenied()
	}
	return h.queueModuleTurn(ctx, req, &permission)
}
