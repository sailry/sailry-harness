//go:build !sailry_no_reminders

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	remindersnode "github.com/sailry/sailry-harness/modules/reminders/node"
)

func appendReminders(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, remindersnode.Module())
}
