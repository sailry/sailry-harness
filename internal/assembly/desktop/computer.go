//go:build !sailry_no_computer

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	computer "github.com/sailry/sailry-harness/modules/computer/desktop"
)

func appendComputer(modules []shell.Module) []shell.Module {
	return append(modules, computer.Register)
}
