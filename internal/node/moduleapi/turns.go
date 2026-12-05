package moduleapi

import "github.com/sailry/sailry-harness/internal/protocol"

// TurnOrigin identifies the native module that initiated an agent turn.
// Harness overwrites Module from the calling module's identity.
type TurnOrigin = protocol.TurnOrigin

// ModuleSessionStart creates a session on a native module's behalf.
// When IdempotencyKey is non-empty, repeating the call within 7 days returns
// the existing session ID without creating a duplicate.
type ModuleSessionStart struct {
	Start protocol.ConversationStart
	// ReuseActiveAssociations selects an active standalone discussion owned by
	// the local user before creating an empty session. Model discussions may
	// try associations in order within their namespace. A silent role or team
	// discussion requires its exact association and current roster selection.
	ReuseActiveAssociations []protocol.ConversationAssociation
	IdempotencyKey          string
}

// ModuleTurn queues an agent turn into an existing session on a native
// module's behalf via Host.QueueModuleTurn.
//
// Error-code contract for Host.QueueModuleTurn:
//   - The ONLY error codes meaning "this session can no longer take turns" are
//     protocol.ErrorCodeNotFound (session does not exist or was removed) and
//     protocol.ErrorCodeExpired (session is archived).
//   - protocol.ErrorCodeBusy reports transient or re-entrant rejection (such as
//     calling QueueModuleTurn for the same session from inside its active turn,
//     or a full queue) and is NOT terminal.
//   - protocol.ErrorCodeConflict is never a terminal "session gone" signal.
type ModuleTurn struct {
	Session        protocol.SessionID
	Message        protocol.ConversationInput
	Origin         TurnOrigin
	IdempotencyKey string
	AutoStart      bool
	// Permission optionally updates a non-discussion session's execution
	// permission before capturing turn settings so reused task sessions follow
	// live Bot/Group permission changes.
	Permission *protocol.Permission
}
