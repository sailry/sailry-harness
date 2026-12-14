package desktop

import "github.com/sailry/sailry-harness/internal/memoryschema"

// RegisterKind registers a memory kind for the desktop Memory settings UI.
// Registration is thread-safe and idempotent. Empty or whitespace-only names are ignored.
func RegisterKind(kind string) { memoryschema.Desktop.RegisterKind(kind) }

// RegisterScope registers a memory scope for the desktop Memory settings UI.
// Registration is thread-safe and idempotent. Empty or whitespace-only names are ignored.
func RegisterScope(scope string) { memoryschema.Desktop.RegisterScope(scope) }

// RegisteredKinds returns a copy of all registered memory kinds in registration order.
func RegisteredKinds() []string { return memoryschema.Desktop.RegisteredKinds() }

// RegisteredScopes returns a copy of all registered memory scopes in registration order.
func RegisteredScopes() []string { return memoryschema.Desktop.RegisteredScopes() }

// IsKindRegistered reports whether kind is currently registered.
func IsKindRegistered(kind string) bool { return memoryschema.Desktop.IsKindRegistered(kind) }

// IsScopeRegistered reports whether scope is currently registered.
func IsScopeRegistered(scope string) bool { return memoryschema.Desktop.IsScopeRegistered(scope) }

// resetRegistryForTest restores the registry to built-in defaults.
func resetRegistryForTest() { memoryschema.Desktop.Reset() }
