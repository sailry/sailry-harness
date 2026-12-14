//go:build !sailry_no_memory

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	memory "github.com/sailry/sailry-harness/modules/memory/desktop"
)

func appendMemory(modules []shell.Module) []shell.Module {
	return append(modules, memory.Register)
}
