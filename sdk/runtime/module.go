package runtime

import (
	"errors"
	"sync"

	"github.com/sailry/sailry-harness/sdk/kernel"
)

// Factory starts one execution backend, owned by its enclosing Kit.
type Factory func(*kernel.Scope) (Runtime, error)

type binding struct {
	mu      sync.RWMutex
	runtime Runtime
}

// Module registers a runtime without importing its concrete implementation.
// The runtime becomes available to dependent modules during Boot.
func Module(id string, factory Factory) kernel.Module {
	return kernel.Module{ID: id, Register: func(s *kernel.Scope) error {
		if factory == nil {
			return errors.New("missing runtime factory")
		}
		return kernel.Provide(s, id, &binding{})
	}, Boot: func(s *kernel.Scope) error {
		b, _ := kernel.Lookup[*binding](s.Kit(), id)
		impl, err := factory(s)
		if err != nil {
			return err
		}
		if impl == nil {
			return errors.New("runtime factory returned nil")
		}
		s.Defer(func() error {
			b.mu.Lock()
			b.runtime = nil
			b.mu.Unlock()
			return impl.Close()
		})
		b.mu.Lock()
		b.runtime = impl
		b.mu.Unlock()
		return nil
	}}
}

// Lookup returns a booted runtime. It never selects an implicit fallback.
func Lookup(k *kernel.Kit, id string) (Runtime, bool) {
	b, ok := kernel.Lookup[*binding](k, id)
	if !ok {
		return nil, false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.runtime, b.runtime != nil
}
