//go:build sailry_no_remote

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendConnections(modules []shell.Module) []shell.Module {
	return modules
}
