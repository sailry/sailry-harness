//go:build !sailry_no_remote

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	connections "github.com/sailry/sailry-harness/modules/connections/desktop"
)

func appendConnections(modules []shell.Module) []shell.Module {
	return append(modules, connections.Register)
}
