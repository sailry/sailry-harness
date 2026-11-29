package settings

import (
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// TeamPageState keeps presentation state with this settings model and lets the
// host discard Node-bound dialogs without owning their drafts.
type TeamPageState interface {
	CloseDialogs()
}

// TeamActions connects existing catalog editors to revision-checked writes.
type TeamActions struct {
	SaveConcurrency     func()
	InstallTeamTemplate func(string, func(kit.Outcome))
	ReadBotMemory       func(string, func(protocol.BotMemory, kit.Outcome))
	SaveBotMemory       func(protocol.BotMemory, string, func(protocol.BotMemory, kit.Outcome))
	UndoBotMemory       func(protocol.BotMemory, func(protocol.BotMemory, kit.Outcome))
	SaveTeam            func(viewmodel.Team, func(kit.Outcome))
	SaveRole            func(viewmodel.Role, func(kit.Outcome))
	RemoveTeam          func(viewmodel.Team, func(kit.Outcome))
	RemoveRole          func(viewmodel.Role, func(kit.Outcome))
}
