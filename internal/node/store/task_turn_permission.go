package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Only this Store entry point can supply the policy to the shared admission
// transaction. In particular neither the caller's origin nor the queue_turn
// command carries the authority to stamp it.
type taskTurnPermissionKey struct{}

func QueueTaskModuleTurn(ctx context.Context, db *sql.Conn, node protocol.NodeID, moduleID string, sessionID protocol.SessionID, message protocol.ConversationInput, origin protocol.TurnOrigin, key string, autoStart bool, permission protocol.Permission, now time.Time) (protocol.TurnID, []protocol.Event, error) {
	ctx = context.WithValue(ctx, taskTurnPermissionKey{}, permission)
	return QueueModuleTurn(ctx, db, node, moduleID, sessionID, message, origin, key, autoStart, now)
}

// A product policy can restrict the session, never authorize a higher level.
func allowsTaskTurnPermission(ceiling, requested protocol.Permission) bool {
	switch ceiling {
	case protocol.PermissionFull:
		return requested == protocol.PermissionFull || requested == protocol.PermissionSmart || requested == protocol.PermissionAsk
	case protocol.PermissionSmart:
		return requested == protocol.PermissionSmart || requested == protocol.PermissionAsk
	case protocol.PermissionAsk, protocol.PermissionProject:
		return requested == protocol.PermissionAsk
	}
	return false
}

func validateTaskTurnSession(session protocol.Session, permission protocol.Permission) error {
	if session.Archived || DiscussionOnly(session) || session.Association.IsDirectoryDiscussion() || session.Profile != nil || session.Delegation != nil || !allowsTaskTurnPermission(session.Config.Permission, permission) {
		return fault(protocol.ErrorCodePermissionDenied, "task policy requires a local execution session with sufficient permission")
	}
	return nil
}

// CheckTaskTurnPermission runs before model creation. The product checks its
// current owner policy separately; Harness owns the live session ceiling.
func CheckTaskTurnPermission(ctx context.Context, db *sql.Conn, inv *AgentInvocation) error {
	origin := inv.Run.TurnOrigin
	if origin == nil || origin.Module == "" || origin.TaskPermission == "" {
		return fault(protocol.ErrorCodePermissionDenied, "missing task policy origin")
	}
	permission := origin.TaskPermission
	if inv.Turn.Config.Permission != permission || inv.Session.Config.Permission != permission {
		return fault(protocol.ErrorCodePermissionDenied, "task execution permission does not match the admitted turn")
	}
	session, err := ReadSession(ctx, db, inv.Session.ID)
	if err != nil {
		return err
	}
	return validateTaskTurnSession(session, permission)
}
