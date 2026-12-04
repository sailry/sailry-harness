package settings

import memorydesktop "github.com/sailry/sailry-harness/modules/memory/desktop"

// RegisterMemoryKind registers a memory kind for the desktop Memory settings UI.
// Built-in kinds are "user", "feedback", and "reference".
func RegisterMemoryKind(kind string) {
	memorydesktop.RegisterKind(kind)
}

// RegisterMemoryScope registers a memory scope for the desktop Memory settings UI.
// Built-in scopes are "global" and "bot".
func RegisterMemoryScope(scope string) {
	memorydesktop.RegisterScope(scope)
}

// RegisteredMemoryKinds returns a copy of all currently registered desktop memory kinds.
func RegisteredMemoryKinds() []string {
	return memorydesktop.RegisteredKinds()
}

// RegisteredMemoryScopes returns a copy of all currently registered desktop memory scopes.
func RegisteredMemoryScopes() []string {
	return memorydesktop.RegisteredScopes()
}

// IsMemoryKindRegistered reports whether kind is currently registered for desktop memory UI.
func IsMemoryKindRegistered(kind string) bool {
	return memorydesktop.IsKindRegistered(kind)
}

// IsMemoryScopeRegistered reports whether scope is currently registered for desktop memory UI.
func IsMemoryScopeRegistered(scope string) bool {
	return memorydesktop.IsScopeRegistered(scope)
}
