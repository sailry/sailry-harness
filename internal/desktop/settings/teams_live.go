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

// RoleSkillDone receives the acknowledged role, not a later roster snapshot.
type RoleSkillDone func(kit.Outcome, viewmodel.Role)

// TeamActions connects existing catalog editors to revision-checked writes.
type TeamActions struct {
	InstallTeamTemplate        func(string, func(kit.Outcome))
	SaveTeam                   func(viewmodel.Team, func(kit.Outcome))
	SaveRole                   func(viewmodel.Role, func(kit.Outcome))
	RemoveTeam                 func(viewmodel.Team, func(kit.Outcome))
	RemoveRole                 func(viewmodel.Role, func(kit.Outcome))
	ToggleRoleSkill            func(role viewmodel.Role, skillID string, enabled bool, done RoleSkillDone)
	RemoveRoleSkill            func(role viewmodel.Role, skillID string, done RoleSkillDone)
	InstallRoleSkillFromGlobal func(role viewmodel.Role, globalSkillID string, done RoleSkillDone)
	InstallRoleSkillFromMarket func(role viewmodel.Role, marketSkillID string, done RoleSkillDone)
	OpenMarketBots             func()
}
