package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	EventID                     = protocol.EventID
	ScheduleID                  = protocol.ScheduleID
	JobID                       = protocol.JobID
	DispatchTiming              = protocol.DispatchTiming
	DispatchTimingOncePayload   = protocol.DispatchTimingOncePayload
	DispatchTimingEveryPayload  = protocol.DispatchTimingEveryPayload
	DispatchTimingWeeklyPayload = protocol.DispatchTimingWeeklyPayload
	DispatchStatus              = protocol.DispatchStatus
	DispatchJob                 = protocol.DispatchJob
	DispatchPage                = protocol.DispatchPage
)

const (
	DispatchStatusQueued    = protocol.DispatchStatusQueued
	DispatchStatusRunning   = protocol.DispatchStatusRunning
	DispatchStatusCompleted = protocol.DispatchStatusCompleted
	DispatchStatusFailed    = protocol.DispatchStatusFailed
	DispatchStatusCancelled = protocol.DispatchStatusCancelled
	DispatchStatusUnknown   = protocol.DispatchStatusUnknown
)
