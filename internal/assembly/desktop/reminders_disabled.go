//go:build sailry_no_reminders

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendReminders(modules []shell.Module) []shell.Module {
	return modules
}
