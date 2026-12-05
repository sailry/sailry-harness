package node

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

type (
	DispatchProvider   = moduleapi.DispatchProvider
	WakeProvider       = moduleapi.WakeProvider
	WakeMissedPolicy   = moduleapi.WakeMissedPolicy
	WakeEvent          = moduleapi.WakeEvent
	WakeSchedule       = moduleapi.WakeSchedule
	TurnOrigin         = moduleapi.TurnOrigin
	ModuleSessionStart = moduleapi.ModuleSessionStart
	// ModuleTurn configures Host.QueueModuleTurn.
	//
	// Error-code contract for Host.QueueModuleTurn:
	//   - The ONLY error codes that mean "this session can no longer take turns"
	//     are protocol.ErrorCodeNotFound (missing or removed session) and
	//     protocol.ErrorCodeExpired (archived session).
	//   - protocol.ErrorCodeBusy indicates same-session re-entrancy or transient
	//     queue contention and is NOT terminal.
	//   - protocol.ErrorCodeConflict is never terminal and must never be treated
	//     as "session archived or gone".
	ModuleTurn             = moduleapi.ModuleTurn
	TaskTurnPermissionHost = moduleapi.TaskTurnPermissionHost
	TaskTurnGuidanceHost   = moduleapi.TaskTurnGuidanceHost
)

const (
	WakeMissedSkip     = moduleapi.WakeMissedSkip
	WakeMissedCoalesce = moduleapi.WakeMissedCoalesce
)
