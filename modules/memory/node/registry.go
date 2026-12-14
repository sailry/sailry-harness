package memorynode

import "github.com/sailry/sailry-harness/internal/memoryschema"

// RegisterKind registers a memory kind for new writes and tool schemas.
// Registration is thread-safe and idempotent. Empty or whitespace-only names are ignored.
func RegisterKind(kind string) { memoryschema.Node.RegisterKind(kind) }

// RegisterScope registers a memory scope.
// Registration is thread-safe and idempotent. Empty or whitespace-only names are ignored.
func RegisterScope(scope string) { memoryschema.Node.RegisterScope(scope) }

// RegisteredKinds returns a copy of all registered memory kinds in registration order.
func RegisteredKinds() []string { return memoryschema.Node.RegisteredKinds() }

// RegisteredScopes returns a copy of all registered memory scopes in registration order.
func RegisteredScopes() []string { return memoryschema.Node.RegisteredScopes() }

// IsKindRegistered reports whether kind is currently registered.
func IsKindRegistered(kind string) bool { return memoryschema.Node.IsKindRegistered(kind) }

// IsScopeRegistered reports whether scope is currently registered.
func IsScopeRegistered(scope string) bool { return memoryschema.Node.IsScopeRegistered(scope) }

// resetRegistryForTest restores the registry to built-in defaults.
func resetRegistryForTest() { memoryschema.Node.Reset() }
