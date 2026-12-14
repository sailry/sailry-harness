//go:build !sailry_no_teams

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	teams "github.com/sailry/sailry-harness/modules/teams/desktop"
)

func appendTeams(modules []shell.Module) []shell.Module {
	return append(modules, teams.Register)
}
