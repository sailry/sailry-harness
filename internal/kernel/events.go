package kernel

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
)

// RawEvent carries a JSON-encoded domain event across plugin/transport boundaries.
type RawEvent struct {
	Name    string
	Payload json.RawMessage
}

type eventListenerConfig struct {
	owner    string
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

// ListenerOwner annotates a direct subscription for diagnostics.
// Scoped registrations always use the owning module.
func ListenerOwner(owner string) EventOption { return func(c *eventListenerConfig) { c.owner = owner } }

// Priority sets listener execution priority (higher runs first).
func Priority(p int) EventOption {
	return func(c *eventListenerConfig) { c.priority = p }
}

// Isolate logs listener errors and continues dispatching remaining listeners.
func Isolate() EventOption {
	return func(c *eventListenerConfig) { c.isolate = true }
}

type eventListener struct {
	owner, contract string
	name            string
	priority        int
	isolate         bool
	order           uint64
	typed           func(context.Context, any) error
	raw             func(context.Context, *RawEvent) error
}

// EventBus is a lightweight in-process domain event registry supporting both
// typed Go listeners and raw JSON listeners with priority ordering and isolation.
type EventBus struct {
	trace     atomic.Pointer[traceWriter]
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
		owner: cfg.owner, name: cfg.name,
		priority: cfg.priority,
		isolate:  cfg.isolate,
		typed:    fn,
	}, false)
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
		owner: cfg.owner, name: cfg.name,
		priority: cfg.priority,
		isolate:  cfg.isolate,
		raw:      fn,
	}, false)
}

func (b *EventBus) add(eventName string, l eventListener, unique bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	l.order = b.seq
	list := b.listeners[eventName]
	if l.name != "" {
		if unique && slices.ContainsFunc(list, func(cur eventListener) bool { return cur.name == l.name }) {
			return false
		}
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
	return true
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
	for i, l := range list {
		end := b.beginDelivery(eventName, i, l)
		var err error
		if l.typed != nil {
			err = l.typed(ctx, payload)
		} else if l.raw != nil {
			if !rawReady {
				encoded, mErr := json.Marshal(payload)
				if mErr != nil {
					end(mErr)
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
		end(err)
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
	for i, l := range list {
		end := b.beginDelivery(eventName, i, l)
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
		end(err)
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

func (b *EventBus) subscribe(event, owner, contract string, fn func(context.Context, any) error, opts ...EventOption) bool {
	var cfg eventListenerConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return b.add(event, eventListener{owner: owner, contract: contract, name: cfg.name, priority: cfg.priority, isolate: cfg.isolate, typed: fn}, true)
}

// HasListeners lets producers skip preparing expensive optional event data.
func (b *EventBus) HasListeners(event string) bool {
	if b == nil {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.listeners[event]) > 0
}
