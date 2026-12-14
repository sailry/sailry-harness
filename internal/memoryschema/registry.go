// Package memoryschema shares memory declarations without loading the settings
// UI or the Node's memory services. The two hosts register independently.
package memoryschema

import (
	"slices"
	"strings"
	"sync"
)

var (
	Desktop = newRegistry()
	Node    = newRegistry()
)

type Registry struct {
	mu            sync.RWMutex
	kinds, scopes []string
}

func newRegistry() *Registry {
	r := new(Registry)
	r.Reset()
	return r
}

// Reset restores the built-in declarations for an isolated test.
func (r *Registry) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kinds = []string{"user", "feedback", "reference"}
	r.scopes = []string{"global", "bot"}
}

func (r *Registry) register(names *[]string, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(*names, name) {
		*names = append(*names, name)
	}
}

func (r *Registry) RegisterKind(kind string)   { r.register(&r.kinds, kind) }
func (r *Registry) RegisterScope(scope string) { r.register(&r.scopes, scope) }

func (r *Registry) RegisteredKinds() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.kinds)
}

func (r *Registry) RegisteredScopes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.scopes)
}

func (r *Registry) IsKindRegistered(kind string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Contains(r.kinds, kind)
}

func (r *Registry) IsScopeRegistered(scope string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Contains(r.scopes, scope)
}
