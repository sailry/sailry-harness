//go:build sailry_no_teams

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendTeams(modules []shell.Module) []shell.Module {
	return modules
}
