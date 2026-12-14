//go:build sailry_no_memory

package memory

// Preserve the SDK surface without linking the optional memory module.
func RegisterKind(kind string)            {}
func RegisterScope(scope string)          {}
func RegisteredKinds() []string           { return nil }
func RegisteredScopes() []string          { return nil }
func IsKindRegistered(kind string) bool   { return false }
func IsScopeRegistered(scope string) bool { return false }
