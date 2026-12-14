package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var (
	_ moduleapi.TaskTurnPermissionHost = nodeModuleHost{}
	_ moduleapi.TaskTurnGuidanceHost   = nodeModuleHost{}
)

func (h nodeModuleHost) QueueModuleTurnWithPermission(ctx context.Context, req moduleapi.ModuleTurn, permission protocol.Permission) (protocol.TurnID, error) {
	if !h.projectWorkPolicy {
		return protocol.TurnID{}, permissionDenied()
	}
	return h.queueModuleTurn(ctx, req, &permission)
}

func (h nodeModuleHost) GuideModuleTurnWithPermission(ctx context.Context, req moduleapi.ModuleTurn, permission protocol.Permission) (protocol.TurnID, bool, error) {
	if !h.projectWorkPolicy {
		return protocol.TurnID{}, false, permissionDenied()
	}
	if h.node == nil || h.moduleID == "" {
		return protocol.TurnID{}, false, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.TurnID{}, false, err
	}
	if h.turnSession != (protocol.SessionID{}) && h.turnSession == req.Session {
		return protocol.TurnID{}, false, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "re-entrant GuideModuleTurn is not allowed from inside the same session's active turn"}
	}
	if active, ok := engine.ActiveTurnSession(ctx); ok && active == req.Session {
		return protocol.TurnID{}, false, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "re-entrant GuideModuleTurn is not allowed from inside the same session's active turn"}
	}
	origin := req.Origin
	origin.Module = h.moduleID
	ctx = h.node.pluginContext(ctx)
	publication := h.node.agent.LockPublication()
	var (
		turnID    protocol.TurnID
		recipient protocol.TurnID
		guided    bool
		queue     protocol.ConversationQueue
		runs      []protocol.ConversationRun
		changes   []protocol.Event
	)
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		localCtx = store.WithProjectWorkModule(localCtx, h.moduleID)
		turnID, recipient, guided, queue, runs, changes, err = store.GuideTaskModuleTurn(localCtx, db, h.node.ID(), h.moduleID, req.Session, req.Message, origin, req.IdempotencyKey, permission, h.Now())
		if err != nil || len(changes) == 0 {
			return err
		}
		_, err = store.RecordEvents(localCtx, db, h.node.ID(), changes)
		return err
	})
	if err == nil && len(changes) != 0 {
		if guided && recipient != (protocol.TurnID{}) {
			h.node.agent.QueueCommitted(
				protocol.ConversationQueueUpdate{Session: req.Session, Queue: queue, Runs: runs},
				&protocol.CommandGuideQueuedTurnPayload{Turn: turnID, Recipient: recipient},
			)
		}
		h.node.conversationEvents(changes)
	}
	publication()
	if err != nil {
		return protocol.TurnID{}, false, err
	}
	if len(changes) != 0 {
		h.node.publish()
		h.node.agent.Committed()
	}
	return turnID, guided, nil
}
