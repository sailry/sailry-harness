package moduleapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
)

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

// RawEvent carries a JSON-encoded domain event across plugin/transport boundaries.
type RawEvent struct {
	Name    string
	Payload json.RawMessage
}

type eventListenerConfig struct {
	name     string
	priority int
	isolate  bool
}

// EventOption configures an EventBus listener.
type EventOption func(*eventListenerConfig)

// ListenerName assigns a stable name so the listener can be removed with Off.
func ListenerName(name string) EventOption {
	return func(c *eventListenerConfig) { c.name = name }
}

// Priority sets listener execution priority (higher runs first).
func Priority(p int) EventOption {
	return func(c *eventListenerConfig) { c.priority = p }
}

// Isolate logs listener errors and continues dispatching remaining listeners.
func Isolate() EventOption {
	return func(c *eventListenerConfig) { c.isolate = true }
}

type eventListener struct {
	name     string
	priority int
	isolate  bool
	order    uint64
	typed    func(context.Context, any) error
	raw      func(context.Context, *RawEvent) error
}

// EventBus is a lightweight in-process domain event registry supporting both
// typed Go listeners and raw JSON listeners with priority ordering and isolation.
type EventBus struct {
	mu        sync.RWMutex
	seq       uint64
	listeners map[string][]eventListener
}

func NewEventBus() *EventBus {
	return &EventBus{listeners: map[string][]eventListener{}}
}

func (b *EventBus) On(eventName string, fn func(context.Context, any) error, opts ...EventOption) {
	if b == nil || eventName == "" || fn == nil {
		return
	}
	var cfg eventListenerConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	b.add(eventName, eventListener{
		name:     cfg.name,
		priority: cfg.priority,
		isolate:  cfg.isolate,
		typed:    fn,
	})
}

func (b *EventBus) OnRaw(eventName string, fn func(context.Context, *RawEvent) error, opts ...EventOption) {
	if b == nil || eventName == "" || fn == nil {
		return
	}
	var cfg eventListenerConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	b.add(eventName, eventListener{
		name:     cfg.name,
		priority: cfg.priority,
		isolate:  cfg.isolate,
		raw:      fn,
	})
}

func (b *EventBus) add(eventName string, l eventListener) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	l.order = b.seq
	list := b.listeners[eventName]
	if l.name != "" {
		list = slices.DeleteFunc(list, func(cur eventListener) bool { return cur.name == l.name })
	}
	list = append(list, l)
	slices.SortStableFunc(list, func(a, b eventListener) int {
		if a.priority != b.priority {
			if a.priority > b.priority {
				return -1
			}
			return 1
		}
		if a.order < b.order {
			return -1
		}
		if a.order > b.order {
			return 1
		}
		return 0
	})
	b.listeners[eventName] = list
}

func (b *EventBus) Off(eventName, listenerName string) {
	if b == nil || eventName == "" || listenerName == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	list := slices.DeleteFunc(b.listeners[eventName], func(cur eventListener) bool { return cur.name == listenerName })
	if len(list) == 0 {
		delete(b.listeners, eventName)
	} else {
		b.listeners[eventName] = list
	}
}

func (b *EventBus) snapshot(eventName string) []eventListener {
	if b == nil || eventName == "" {
		return nil
	}
	b.mu.RLock()
	list := slices.Clone(b.listeners[eventName])
	b.mu.RUnlock()
	return list
}

func (b *EventBus) Emit(ctx context.Context, eventName string, payload any) error {
	list := b.snapshot(eventName)
	if len(list) == 0 {
		return nil
	}
	var rawBuf json.RawMessage
	var rawReady bool
	for _, l := range list {
		var err error
		if l.typed != nil {
			err = l.typed(ctx, payload)
		} else if l.raw != nil {
			if !rawReady {
				encoded, mErr := json.Marshal(payload)
				if mErr != nil {
					if l.isolate {
						slog.Warn("event bus marshal failed", "event", eventName, "listener", l.name, "err", mErr)
						continue
					}
					return mErr
				}
				rawBuf = encoded
				rawReady = true
			}
			rawEv := &RawEvent{Name: eventName, Payload: slices.Clone(rawBuf)}
			err = l.raw(ctx, rawEv)
			if err == nil {
				rawBuf = rawEv.Payload
			}
		}
		if err != nil {
			if l.isolate {
				slog.Warn("event bus listener failed", "event", eventName, "listener", l.name, "err", err)
				continue
			}
			return err
		}
	}
	return nil
}

func (b *EventBus) EmitRaw(ctx context.Context, eventName string, payload *json.RawMessage) error {
	list := b.snapshot(eventName)
	if len(list) == 0 {
		return nil
	}
	var cur json.RawMessage
	if payload != nil {
		cur = slices.Clone(*payload)
	}
	for _, l := range list {
		var err error
		if l.raw != nil {
			rawEv := &RawEvent{Name: eventName, Payload: cur}
			err = l.raw(ctx, rawEv)
			if err == nil {
				cur = rawEv.Payload
			}
		} else if l.typed != nil {
			err = l.typed(ctx, cur)
		}
		if err != nil {
			if l.isolate {
				slog.Warn("event bus raw listener failed", "event", eventName, "listener", l.name, "err", err)
				continue
			}
			return err
		}
	}
	if payload != nil {
		*payload = cur
	}
	return nil
}
