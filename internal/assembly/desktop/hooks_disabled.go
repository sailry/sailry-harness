//go:build sailry_no_hooks

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendHooks(modules []shell.Module) []shell.Module {
	return modules
}
