// Package kernel assembles a closed set of modules for one application,
// profile or window. It has no dependency on a UI, storage or transport.
package kernel

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// Module only declares wiring. Register publishes contributions and installs
// listeners. Boot can use all registered contributions and start workers.
type Module struct {
	ID       string
	Requires []string
	Register func(*Scope) error
	// Validate checks the frozen registry before any Boot runs.
	Validate func(*Kit) error
	Boot     func(*Scope) error
}

// Order checks the entire graph before any module code is executed.
// Independent roots are visited in declaration order.
func Order(modules []Module) ([]Module, error) {
	roots := make([]string, len(modules))
	for i, m := range modules {
		roots[i] = m.ID
	}
	return Select(modules, roots...)
}

// Select resolves only the requested modules and their transitive dependencies.
// A missing unselected dependency does not affect another profile.
func Select(modules []Module, roots ...string) ([]Module, error) {
	index := make(map[string]Module, len(modules))
	for _, m := range modules {
		if m.ID == "" || strings.TrimSpace(m.ID) != m.ID {
			return nil, fmt.Errorf("invalid module ID %q", m.ID)
		}
		if _, exists := index[m.ID]; exists {
			return nil, fmt.Errorf("duplicate module %q", m.ID)
		}
		index[m.ID] = m
	}
	var result []Module
	var path []string
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("module cycle: %s -> %s", strings.Join(path, " -> "), id)
		}
		m, ok := index[id]
		if !ok {
			return fmt.Errorf("%s requires missing module %q", strings.Join(path, " -> "), id)
		}
		state[id] = 1
		path = append(path, id)
		for _, dep := range m.Requires {
			if err := visit(dep); err != nil {
				return err
			}
		}
		path = path[:len(path)-1]
		state[id] = 2
		result = append(result, m)
		return nil
	}
	for _, id := range roots {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// Kit owns one assembly. Contributions are immutable after registration.
type Kit struct {
	trace    *traceWriter
	ctx      context.Context
	stop     context.CancelFunc
	bus      *EventBus
	services map[reflect.Type]map[string]entry
	scopes   []*Scope
	frozen   bool
	once     sync.Once
	err      error
}
type entry struct {
	owner string
	value any
}
type Scope struct {
	kit       *Kit
	id        string
	requires  []string
	listeners []string
	cleanup   []func() error
	mu        sync.Mutex
	closing   bool
	active    sync.WaitGroup
}

func (s *Scope) ID() string               { return s.id }
func (s *Scope) Context() context.Context { return s.kit.ctx }
func (s *Scope) Kit() *Kit                { return s.kit }
func (k *Kit) Events() *EventBus          { return k.bus }

// Defer records a cleanup during Register or Boot. Each acquired resource
// should be registered immediately, including during partially failed startup.
func (s *Scope) Defer(close func() error) { s.cleanup = append(s.cleanup, close) }

// Provide registers a named contribution. Different contracts can use the
// same name. Duplicate providers for a single contract are rejected.
func Provide[T any](s *Scope, name string, value T) error {
	k := s.kit
	if k.frozen {
		return errors.New("registration is closed")
	}
	if name == "" || strings.TrimSpace(name) != name {
		return errors.New("invalid contribution name")
	}
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return fmt.Errorf("nil contribution %q", name)
	}
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return fmt.Errorf("nil contribution %q", name)
		}
	}
	typ := reflect.TypeFor[T]()
	entries := k.services[typ]
	if entries == nil {
		entries = map[string]entry{}
		k.services[typ] = entries
	}
	if old, ok := entries[name]; ok {
		return fmt.Errorf("%s %q already provided by %s", typ, name, old.owner)
	}
	entries[name] = entry{s.id, value}
	return nil
}

func Lookup[T any](k *Kit, name string) (T, bool) {
	e := k.services[reflect.TypeFor[T]()][name]
	v, ok := e.value.(T)
	return v, ok
}

// Names returns an independent, deterministic view of the registered IDs.
func Names[T any](k *Kit) []string {
	entries := k.services[reflect.TypeFor[T]()]
	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// begin pins the owning module until a callback returns.
func (s *Scope) begin(ctx context.Context) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if s.closing || s.kit.ctx.Err() != nil {
		return nil, nil, context.Canceled
	}
	s.active.Add(1)
	call, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.kit.ctx, cancel)
	return call, func() { stop(); cancel(); s.active.Done() }, nil
}

// Handlers are point-to-point contracts, independent of broadcast events.
type handler[I, O any] struct {
	scope *Scope
	run   func(context.Context, I) (O, error)
}

var ErrNoHandler = errors.New("no matching handler")

// Handle registers one owner for a name and input/output type pair.
func Handle[I, O any](s *Scope, name string, fn func(context.Context, I) (O, error)) error {
	if fn == nil {
		return errors.New("nil request handler")
	}
	return Provide(s, name, handler[I, O]{s, fn})
}

// Request dispatches to one matching handler and propagates cancellation.
func Request[I, O any](ctx context.Context, k *Kit, name string, in I) (O, error) {
	var zero O
	h, ok := Lookup[handler[I, O]](k, name)
	if !ok {
		return zero, fmt.Errorf("%w: %q", ErrNoHandler, name)
	}
	call, done, err := h.scope.begin(ctx)
	if err != nil {
		return zero, err
	}
	defer done()
	return h.run(call, in)
}

// On registers one scoped listener per module and event. In-flight listeners
// finish before module resources close, even if Emit already copied the list.
func On[T any](s *Scope, name string, handler func(context.Context, T) error, opts ...EventOption) error {
	if name == "" || handler == nil {
		return errors.New("invalid event listener")
	}
	if s.kit.frozen {
		return errors.New("registration is closed")
	}
	id := "module:" + s.id
	bus := s.kit.bus
	opts = append(slices.Clone(opts), ListenerName(id))
	if !bus.subscribe(name, s.id, reflect.TypeFor[T]().String(), func(ctx context.Context, raw any) error {
		call, done, err := s.begin(ctx)
		if err != nil {
			return nil
		}
		defer done()
		value, ok := raw.(T)
		if !ok {
			return fmt.Errorf("event %q expected %s, received %T", name, reflect.TypeFor[T](), raw)
		}
		return handler(call, value)
	}, opts...) {
		return fmt.Errorf("duplicate listener %q on %q", id, name)
	}
	s.listeners = append(s.listeners, name)
	s.Defer(func() error { bus.Off(name, id); return nil })
	return nil
}

func Start(ctx context.Context, modules ...Module) (*Kit, error) {
	k, err := StartWithEvents(ctx, NewEventBus(), modules...)
	if err == nil {
		k.Capture("kernel", nil)
	}
	return k, err
}
func StartWithEvents(ctx context.Context, bus *EventBus, modules ...Module) (*Kit, error) {
	order, err := Order(modules)
	if err != nil {
		return nil, err
	}
	if bus == nil {
		return nil, errors.New("missing event bus")
	}
	ctx, stop := context.WithCancel(ctx)
	k := &Kit{ctx: ctx, stop: stop, bus: bus, services: map[reflect.Type]map[string]entry{}}
	k.traceEvents()
	ready := false
	defer func() {
		if !ready {
			_ = k.Close()
		}
	}()
	for _, m := range order {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, k.Close())
		}
		scope := &Scope{kit: k, id: m.ID, requires: slices.Clone(m.Requires)}
		k.scopes = append(k.scopes, scope)
		if m.Register != nil {
			if err := m.Register(scope); err != nil {
				return nil, errors.Join(fmt.Errorf("register %s: %w", m.ID, err), k.Close())
			}
		}
	}
	k.frozen = true
	for _, m := range order {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, k.Close())
		}
		if m.Validate != nil {
			if err := m.Validate(k); err != nil {
				return nil, errors.Join(fmt.Errorf("validate %s: %w", m.ID, err), k.Close())
			}
		}
	}
	for i, m := range order {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, k.Close())
		}
		if m.Boot != nil {
			if err := m.Boot(k.scopes[i]); err != nil {
				return nil, errors.Join(fmt.Errorf("boot %s: %w", m.ID, err), k.Close())
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, k.Close())
	}
	ready = true
	return k, nil
}

// Close runs outside event callbacks. It cancels workers, drains callbacks
// and releases resources in reverse dependency and acquisition order.
func (k *Kit) Close() error {
	k.once.Do(func() {
		k.stop()
		if k.trace != nil {
			defer k.trace.close()
			defer k.bus.trace.CompareAndSwap(k.trace, nil)
		}
		for _, s := range k.scopes {
			s.mu.Lock()
			s.closing = true
			s.mu.Unlock()
		}
		for _, s := range k.scopes {
			s.active.Wait()
		}
		for i := len(k.scopes) - 1; i >= 0; i-- {
			s := k.scopes[i]
			for j := len(s.cleanup) - 1; j >= 0; j-- {
				k.err = errors.Join(k.err, s.cleanup[j]())
			}
		}
	})
	return k.err
}
