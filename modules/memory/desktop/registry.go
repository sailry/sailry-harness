package desktop

import (
	"slices"
	"strings"
	"sync"
)

var (
	registryMu sync.RWMutex

	builtinKinds  = []string{"user", "feedback", "reference"}
	builtinScopes = []string{"global", "bot"}

	registeredKinds  = slices.Clone(builtinKinds)
	registeredScopes = slices.Clone(builtinScopes)
)

// RegisterKind registers a memory kind for the desktop Memory settings UI.
// Registration is thread-safe and idempotent. Empty or whitespace-only names are ignored.
func RegisterKind(kind string) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if !slices.Contains(registeredKinds, kind) {
		registeredKinds = append(registeredKinds, kind)
	}
}

// RegisterScope registers a memory scope for the desktop Memory settings UI.
// Registration is thread-safe and idempotent. Empty or whitespace-only names are ignored.
func RegisterScope(scope string) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if !slices.Contains(registeredScopes, scope) {
		registeredScopes = append(registeredScopes, scope)
	}
}

// RegisteredKinds returns a copy of all registered memory kinds in registration order.
func RegisteredKinds() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return slices.Clone(registeredKinds)
}

// RegisteredScopes returns a copy of all registered memory scopes in registration order.
func RegisteredScopes() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return slices.Clone(registeredScopes)
}

// IsKindRegistered reports whether kind is currently registered.
func IsKindRegistered(kind string) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return slices.Contains(registeredKinds, kind)
}

// IsScopeRegistered reports whether scope is currently registered.
func IsScopeRegistered(scope string) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return slices.Contains(registeredScopes, scope)
}

// resetRegistryForTest restores the registry to built-in defaults.
func resetRegistryForTest() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registeredKinds = slices.Clone(builtinKinds)
	registeredScopes = slices.Clone(builtinScopes)
}
