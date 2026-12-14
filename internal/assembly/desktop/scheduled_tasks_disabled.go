//go:build sailry_no_scheduled_tasks

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendScheduledTasks(modules []shell.Module) []shell.Module {
	return modules
}
