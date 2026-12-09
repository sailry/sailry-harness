package settings

import (
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// TeamPageState keeps presentation state with this settings model and lets the
// host discard Node-bound dialogs without owning their drafts.
type TeamPageState interface {
	CloseDialogs()
}

// TeamActions connects existing catalog editors to revision-checked writes.
type TeamActions struct {
	InstallTeamTemplate        func(string, func(kit.Outcome))
	SaveTeam                   func(viewmodel.Team, func(kit.Outcome))
	SaveRole                   func(viewmodel.Role, func(kit.Outcome))
	RemoveTeam                 func(viewmodel.Team, func(kit.Outcome))
	RemoveRole                 func(viewmodel.Role, func(kit.Outcome))
	ToggleRoleSkill            func(roleID, skillID string, enabled bool, done func(kit.Outcome))
	RemoveRoleSkill            func(roleID, skillID string, done func(kit.Outcome))
	InstallRoleSkillFromGlobal func(roleID, globalSkillID string, done func(kit.Outcome))
	InstallRoleSkillFromMarket func(roleID, marketSkillID string, done func(kit.Outcome))
	OpenMarketBots             func()
}
