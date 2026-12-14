//go:build sailry_no_statistics

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendStatistics(modules []shell.Module) []shell.Module {
	return modules
}
