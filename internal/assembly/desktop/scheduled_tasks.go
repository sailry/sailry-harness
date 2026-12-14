//go:build !sailry_no_scheduled_tasks

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	scheduledtasksdesktop "github.com/sailry/sailry-harness/modules/scheduled-tasks/desktop"
)

func appendScheduledTasks(modules []shell.Module) []shell.Module {
	return append(modules, scheduledtasksdesktop.Register)
}
