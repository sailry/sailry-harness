//go:build sailry_no_memory

package settings

// Preserve the SDK surface without linking the optional memory module.
func RegisterMemoryKind(kind string)            {}
func RegisterMemoryScope(scope string)          {}
func RegisteredMemoryKinds() []string           { return nil }
func RegisteredMemoryScopes() []string          { return nil }
func IsMemoryKindRegistered(kind string) bool   { return false }
func IsMemoryScopeRegistered(scope string) bool { return false }
