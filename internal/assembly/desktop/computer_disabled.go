//go:build sailry_no_computer

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendComputer(modules []shell.Module) []shell.Module {
	return modules
}
