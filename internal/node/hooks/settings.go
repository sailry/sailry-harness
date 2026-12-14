package hooks

import (
	hooksettings "github.com/sailry/sailry-harness/internal/node/hooks/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type Entry = hooksettings.Entry

func Scripts(settings protocol.HooksSettings, phase protocol.HooksPhase) []Entry {
	return hooksettings.Scripts(settings, phase)
}
func MatchesTool(script protocol.HooksScript, tool string) bool {
	return hooksettings.MatchesTool(script, tool)
}
func ScriptsForTool(settings protocol.HooksSettings, phase protocol.HooksPhase, tool string) []Entry {
	return hooksettings.ScriptsForTool(settings, phase, tool)
}
func Validate(settings protocol.HooksSettings) error { return hooksettings.Validate(settings) }
