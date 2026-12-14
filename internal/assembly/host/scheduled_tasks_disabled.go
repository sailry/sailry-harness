//go:build sailry_no_scheduled_tasks

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendScheduledTasks(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
