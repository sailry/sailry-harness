//go:build !sailry_no_statistics

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	statisticsdesktop "github.com/sailry/sailry-harness/modules/statistics/desktop"
)

func appendStatistics(modules []shell.Module) []shell.Module {
	return append(modules, statisticsdesktop.Register)
}
