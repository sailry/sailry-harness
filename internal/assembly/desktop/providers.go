//go:build !sailry_no_providers

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	providers "github.com/sailry/sailry-harness/modules/providers/desktop"
)

func appendProviders(modules []shell.Module) []shell.Module {
	return append(modules, providers.Register)
}
