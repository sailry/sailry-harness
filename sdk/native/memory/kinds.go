//go:build !sailry_no_memory

package memory

import "github.com/sailry/sailry-harness/internal/memoryschema"

// RegisterKind registers a memory kind for new writes and memory tool schemas.
// Built-in kinds are "user", "feedback", and "reference".
func RegisterKind(kind string) {
	memoryschema.Node.RegisterKind(kind)
}

// RegisterScope registers a memory scope.
// Built-in scopes are "global" and "bot".
func RegisterScope(scope string) {
	memoryschema.Node.RegisterScope(scope)
}

// RegisteredKinds returns a copy of all currently registered memory kinds.
func RegisteredKinds() []string {
	return memoryschema.Node.RegisteredKinds()
}

// RegisteredScopes returns a copy of all currently registered memory scopes.
func RegisteredScopes() []string {
	return memoryschema.Node.RegisteredScopes()
}

// IsKindRegistered reports whether kind is currently registered.
func IsKindRegistered(kind string) bool {
	return memoryschema.Node.IsKindRegistered(kind)
}

// IsScopeRegistered reports whether scope is currently registered.
func IsScopeRegistered(scope string) bool {
	return memoryschema.Node.IsScopeRegistered(scope)
}
