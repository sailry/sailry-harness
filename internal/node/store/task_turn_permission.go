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

// GuideTaskModuleTurn delivers mid-flight guidance to the active running task
// turn of sessionID under the provider's permission ceiling. If no task turn is
// currently running, it falls back to queueing a policy-bound follow-up turn.
func GuideTaskModuleTurn(ctx context.Context, db *sql.Conn, node protocol.NodeID, moduleID string, sessionID protocol.SessionID, message protocol.ConversationInput, origin protocol.TurnOrigin, key string, permission protocol.Permission, now time.Time) (turnID, recipient protocol.TurnID, guided bool, queue protocol.ConversationQueue, runs []protocol.ConversationRun, events []protocol.Event, err error) {
	session, err := ReadSession(ctx, db, sessionID)
	if err != nil {
		return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, err
	}
	if err := validateTaskTurnSession(session, permission); err != nil {
		return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, err
	}
	active, err := readBodies[protocol.ConversationRun](ctx, db, "SELECT a.body FROM agent_runs a JOIN turns t ON t.id=a.turn WHERE t.session=?1 AND json_extract(a.body,'$.status')='running' ORDER BY a.rowid DESC LIMIT 1", sessionID.String())
	if err != nil {
		return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, err
	}
	if len(active) == 1 && active[0].Kind == protocol.ConversationRunKindTask && !active[0].Notice {
		target := active[0]
		checker := newGuidanceConsumability(target)
		ceiling, eligible, err := checker.taskCeiling(ctx, db)
		if err != nil {
			return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, err
		}
		if eligible {
			if !allowsTaskTurnPermission(ceiling, permission) {
				return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, fault(protocol.ErrorCodePermissionDenied, "guidance permission exceeds running task turn")
			}
			admitted, admitEvents, err := QueueTaskModuleTurn(ctx, db, node, moduleID, sessionID, message, origin, key, false, permission, now)
			if err != nil {
				return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, err
			}
			// Idempotent replay produces no new events.
			if len(admitEvents) == 0 {
				return admitted, target.Turn, true, protocol.ConversationQueue{}, nil, nil, nil
			}
			changed, gerr := addressGuidanceInternal(ctx, db, admitted, target.Turn, &now, true)
			if gerr == nil {
				if len(changed) == 0 {
					if r, rerr := ReadAgentRun(ctx, db, admitted); rerr == nil {
						changed = append(changed, r)
					}
				}
				q, qerr := ReadQueue(ctx, db, sessionID)
				if qerr != nil {
					return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, qerr
				}
				allEvents := append([]protocol.Event(nil), admitEvents...)
				if actEvents, aerr := activityEvent(ctx, db, sessionID); aerr == nil {
					allEvents = append(allEvents, actEvents...)
				}
				return admitted, target.Turn, true, q, changed, allEvents, nil
			}
			return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, gerr
		}
	}
	admitted, admitEvents, err := QueueTaskModuleTurn(ctx, db, node, moduleID, sessionID, message, origin, key, true, permission, now)
	if err != nil {
		return protocol.TurnID{}, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, nil, err
	}
	return admitted, protocol.TurnID{}, false, protocol.ConversationQueue{}, nil, admitEvents, nil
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
