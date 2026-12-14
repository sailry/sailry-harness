//go:build sailry_no_connectors

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendConnectors(modules []shell.Module) []shell.Module {
	return modules
}
