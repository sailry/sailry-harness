//go:build !sailry_no_runtime

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	runtime "github.com/sailry/sailry-harness/modules/runtime/desktop"
)

func appendRuntime(modules []shell.Module) []shell.Module {
	return append(modules, runtime.Register)
}
