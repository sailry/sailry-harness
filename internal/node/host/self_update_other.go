//go:build !linux && !darwin

package host

import (
	"context"

	"github.com/sailry/sailry-harness/internal/identity"
)

func localSelfUpdate() selfUpdate { return selfUpdate{} }

func (selfUpdate) installed(identity.HostPackage) bool                { return false }
func (selfUpdate) managed(context.Context, identity.HostPackage) bool { return false }
func (selfUpdate) submit(context.Context, identity.HostPackage, string) error {
	return unavailable("Host self-update is not supported on this platform")
}
