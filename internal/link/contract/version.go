package contract

import (
	"sync/atomic"

	"github.com/sailry/sailry-harness/internal/identity"
)

var productVersionState atomic.Pointer[string]

// SetProductVersion atomically sets the runtime product version used by Link,
// Host and Node components. Passing an empty string clears the override.
func SetProductVersion(version string) {
	if version == "" {
		productVersionState.Store(nil)
		return
	}
	stored := version
	productVersionState.Store(&stored)
}

// CurrentProductVersion returns the active runtime product version without
// racing concurrent Host and Node callers.
func CurrentProductVersion() string { return VersionOr(identity.OfficialVersion) }
func VersionOr(fallback string) string {
	if v := productVersionState.Load(); v != nil {
		return *v
	}
	return fallback
}
