//go:build sailry_no_memory

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendMemory(modules []shell.Module) []shell.Module {
	return modules
}
