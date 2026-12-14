//go:build !sailry_no_provider_status

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	providerstatusnode "github.com/sailry/sailry-harness/modules/provider-status/node"
)

func appendProviderStatus(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, providerstatusnode.Module())
}
