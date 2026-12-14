package kernel

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Manager owns replaceable assemblies whose factories can run side by side.
// A candidate is fully booted before publication. Use a separate Manager for
// each authorization domain. Exclusive resources belong in a parent scope.
type Manager struct {
	change  sync.Mutex
	mu      sync.Mutex
	current *generation
	closed  bool
}

type generation struct {
	kit   *Kit
	users sync.WaitGroup
}

var ErrInactive = errors.New("no active assembly")

// Apply selects a new graph. A failed start leaves the old graph running.
// If applied is true and err is non-nil, the error came from retiring the
// previous graph. The supplied context must outlive the new graph.
func (m *Manager) Apply(ctx context.Context, catalog []Module, roots ...string) (applied bool, err error) {
	m.change.Lock()
	defer m.change.Unlock()
	if m.closed {
		return false, ErrInactive
	}
	selected, err := Select(catalog, roots...)
	if err != nil {
		return false, err
	}
	k, err := Start(ctx, selected...)
	if err != nil {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, errors.Join(err, k.Close())
	}
	m.mu.Lock()
	old := m.current
	m.current = &generation{kit: k}
	m.mu.Unlock()
	if err = old.close(); err != nil {
		return true, fmt.Errorf("retire assembly: %w", err)
	}
	return true, nil
}

// Use pins one graph through the callback. Do not call Apply or Close from
// within the callback. Do not retain the kit after returning.
func (m *Manager) Use(fn func(*Kit) error) error {
	m.mu.Lock()
	g := m.current
	if g == nil {
		m.mu.Unlock()
		return ErrInactive
	}
	g.users.Add(1)
	m.mu.Unlock()
	defer g.users.Done()
	return fn(g.kit)
}

func (g *generation) close() error {
	if g == nil {
		return nil
	}
	g.kit.stop()
	g.users.Wait()
	return g.kit.Close()
}

// Close prevents further updates, cancels the active generation and waits for
// users before releasing resources in reverse order.
func (m *Manager) Close() error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	m.closed = true
	old := m.current
	m.current = nil
	m.mu.Unlock()
	return old.close()
}
