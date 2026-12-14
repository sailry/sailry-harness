package moduleapi

import "github.com/sailry/sailry-harness/internal/kernel"

// Standard domain event names shared between Harness, native modules, and plugins.
const (
	EventTurnCompleted      = "turn.completed"
	EventChannelWSStatus    = "channel.ws.status"
	EventWorkDeliveryQueued = "work.delivery.queued"
)

// WorkDeliveryEvent notifies listeners that a plugin work source has a new
// outbound delivery (task delivery, acceptance, or turn_reply) ready to claim.
type WorkDeliveryEvent struct {
	Package    string `json:"package"`
	SourceID   string `json:"source_id"`
	Event      string `json:"event,omitempty"`
	ExternalID string `json:"external_id,omitempty"`
}

// Keep the native SDK compatible with the shared, profile-owned registry.
type (
	RawEvent    = kernel.RawEvent
	EventOption = kernel.EventOption
	EventBus    = kernel.EventBus
)

func NewEventBus() *EventBus               { return kernel.NewEventBus() }
func ListenerName(name string) EventOption { return kernel.ListenerName(name) }
func Priority(p int) EventOption           { return kernel.Priority(p) }
func Isolate() EventOption                 { return kernel.Isolate() }

func ListenerOwner(name string) EventOption { return kernel.ListenerOwner(name) }
