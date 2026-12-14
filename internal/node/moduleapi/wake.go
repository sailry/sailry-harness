package moduleapi

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// WakeMissedPolicy controls what happens when a wake schedule fires late after
// the Node was stopped or asleep.
type WakeMissedPolicy = contract.WakeMissedPolicy

const (
	WakeMissedSkip     = contract.WakeMissedSkip
	WakeMissedCoalesce = contract.WakeMissedCoalesce
)

// WakeSchedule describes one module-owned durable wake schedule stored in the
// module's native dispatch namespace.
type WakeSchedule = contract.WakeSchedule

// WakeProvider is optionally implemented by a Module that receives durable
// in-process wake callbacks. WakeNamespace is the module's dispatch namespace.
type WakeProvider interface {
	WakeNamespace() string
	OnWake(ctx context.Context, host Host, event WakeEvent) error
}

// WakeEvent delivers one durable wake occurrence to a WakeProvider.
type WakeEvent struct {
	ID          protocol.EventID // stable; a retry delivers the same ID
	Topic       string
	Payload     json.RawMessage
	Schedule    *protocol.ScheduleID // set when a schedule fired it
	ScheduledMs *int64               // the slot it fired for
	Attempt     int                  // 1 on first delivery
}
