// Package kernel exposes the module and event contracts without importing
// the native Node, GUI, networking stack or any preset.
package kernel

import (
	"context"

	"github.com/sailry/sailry-harness/internal/kernel"
)

type (
	Module       = kernel.Module
	Kit          = kernel.Kit
	Scope        = kernel.Scope
	EventBus     = kernel.EventBus
	EventOption  = kernel.EventOption
	RawEvent     = kernel.RawEvent
	ModuleInfo   = kernel.ModuleInfo
	Contribution = kernel.Contribution
	Route        = kernel.Route
	Registry     = kernel.Registry
	Delivery     = kernel.Delivery
)

func Start(ctx context.Context, modules ...Module) (*Kit, error) {
	return kernel.Start(ctx, modules...)
}
func Order(modules []Module) ([]Module, error)        { return kernel.Order(modules) }
func Provide[T any](s *Scope, name string, v T) error { return kernel.Provide(s, name, v) }
func Lookup[T any](k *Kit, name string) (T, bool)     { return kernel.Lookup[T](k, name) }
func Names[T any](k *Kit) []string                    { return kernel.Names[T](k) }
func On[T any](s *Scope, event string, handler func(context.Context, T) error, opts ...EventOption) error {
	return kernel.On(s, event, handler, opts...)
}
func Priority(n int) EventOption { return kernel.Priority(n) }
func Isolate() EventOption       { return kernel.Isolate() }

var ErrNoHandler = kernel.ErrNoHandler

func Handle[I, O any](s *Scope, name string, fn func(context.Context, I) (O, error)) error {
	return kernel.Handle(s, name, fn)
}

func Request[I, O any](ctx context.Context, k *Kit, name string, in I) (O, error) {
	return kernel.Request[I, O](ctx, k, name, in)
}

// Owner returns the registered module ID or the empty string for a missing service.
func Owner[T any](k *Kit, name string) string { return kernel.Owner[T](k, name) }

// Select returns a dependency-ordered subset of a compiled catalog.
func Select(modules []Module, roots ...string) ([]Module, error) {
	return kernel.Select(modules, roots...)
}

// Manager publishes complete isolated assemblies and drains their predecessors.
type Manager = kernel.Manager

var ErrInactive = kernel.ErrInactive
