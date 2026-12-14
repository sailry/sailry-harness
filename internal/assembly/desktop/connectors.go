//go:build !sailry_no_connectors

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	connectors "github.com/sailry/sailry-harness/modules/connectors/desktop"
)

func appendConnectors(modules []shell.Module) []shell.Module {
	return append(modules, connectors.Register)
}
