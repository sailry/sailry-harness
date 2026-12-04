package memory

import memorynode "github.com/sailry/sailry-harness/modules/memory/node"

// RegisterKind registers a memory kind for new writes and memory tool schemas.
// Built-in kinds are "user", "feedback", and "reference".
func RegisterKind(kind string) {
	memorynode.RegisterKind(kind)
}

// RegisterScope registers a memory scope.
// Built-in scopes are "global" and "bot".
func RegisterScope(scope string) {
	memorynode.RegisterScope(scope)
}

// RegisteredKinds returns a copy of all currently registered memory kinds.
func RegisteredKinds() []string {
	return memorynode.RegisteredKinds()
}

// RegisteredScopes returns a copy of all currently registered memory scopes.
func RegisteredScopes() []string {
	return memorynode.RegisteredScopes()
}

// IsKindRegistered reports whether kind is currently registered.
func IsKindRegistered(kind string) bool {
	return memorynode.IsKindRegistered(kind)
}

// IsScopeRegistered reports whether scope is currently registered.
func IsScopeRegistered(scope string) bool {
	return memorynode.IsScopeRegistered(scope)
}
