//go:build !sailry_no_hooks

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	hooks "github.com/sailry/sailry-harness/modules/hooks/desktop"
)

func appendHooks(modules []shell.Module) []shell.Module {
	return append(modules, hooks.Register)
}
