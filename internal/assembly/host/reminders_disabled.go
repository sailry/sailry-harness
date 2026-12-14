//go:build sailry_no_reminders

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendReminders(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
