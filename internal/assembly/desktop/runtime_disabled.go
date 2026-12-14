//go:build sailry_no_runtime

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendRuntime(modules []shell.Module) []shell.Module {
	return modules
}
