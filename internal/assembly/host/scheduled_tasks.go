//go:build !sailry_no_scheduled_tasks

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	scheduledtasksnode "github.com/sailry/sailry-harness/modules/scheduled-tasks/node"
)

func appendScheduledTasks(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, scheduledtasksnode.Module())
}
