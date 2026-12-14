//go:build !sailry_no_provider_status

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	providerstatusdesktop "github.com/sailry/sailry-harness/modules/provider-status/desktop"
)

func appendProviderStatus(modules []shell.Module) []shell.Module {
	return append(modules, providerstatusdesktop.Register)
}
