//go:build !sailry_no_reminders

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	remindersdesktop "github.com/sailry/sailry-harness/modules/reminders/desktop"
)

func appendReminders(modules []shell.Module) []shell.Module {
	return append(modules, remindersdesktop.Register)
}
