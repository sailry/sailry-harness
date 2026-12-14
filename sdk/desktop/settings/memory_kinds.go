//go:build !sailry_no_memory

package settings

import "github.com/sailry/sailry-harness/internal/memoryschema"

// RegisterMemoryKind registers a memory kind for the desktop Memory settings UI.
// Built-in kinds are "user", "feedback", and "reference".
func RegisterMemoryKind(kind string) {
	memoryschema.Desktop.RegisterKind(kind)
}

// RegisterMemoryScope registers a memory scope for the desktop Memory settings UI.
// Built-in scopes are "global" and "bot".
func RegisterMemoryScope(scope string) {
	memoryschema.Desktop.RegisterScope(scope)
}

// RegisteredMemoryKinds returns a copy of all currently registered desktop memory kinds.
func RegisteredMemoryKinds() []string {
	return memoryschema.Desktop.RegisteredKinds()
}

// RegisteredMemoryScopes returns a copy of all currently registered desktop memory scopes.
func RegisteredMemoryScopes() []string {
	return memoryschema.Desktop.RegisteredScopes()
}

// IsMemoryKindRegistered reports whether kind is currently registered for desktop memory UI.
func IsMemoryKindRegistered(kind string) bool {
	return memoryschema.Desktop.IsKindRegistered(kind)
}

// IsMemoryScopeRegistered reports whether scope is currently registered for desktop memory UI.
func IsMemoryScopeRegistered(scope string) bool {
	return memoryschema.Desktop.IsScopeRegistered(scope)
}
