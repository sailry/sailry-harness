// Package desktop selects the modules shipped with Harness.
package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	botdesktop "github.com/sailry/sailry-harness/modules/bot/desktop"
	browser "github.com/sailry/sailry-harness/modules/browser/desktop"
	computer "github.com/sailry/sailry-harness/modules/computer/desktop"
	connections "github.com/sailry/sailry-harness/modules/connections/desktop"
	connectors "github.com/sailry/sailry-harness/modules/connectors/desktop"
	decision "github.com/sailry/sailry-harness/modules/decision/desktop"
	hooks "github.com/sailry/sailry-harness/modules/hooks/desktop"
	knowledge "github.com/sailry/sailry-harness/modules/knowledge/desktop"
	market "github.com/sailry/sailry-harness/modules/market/desktop"
	media "github.com/sailry/sailry-harness/modules/media/desktop"
	memory "github.com/sailry/sailry-harness/modules/memory/desktop"
	ocr "github.com/sailry/sailry-harness/modules/ocr/desktop"
	providerstatusdesktop "github.com/sailry/sailry-harness/modules/provider-status/desktop"
	providers "github.com/sailry/sailry-harness/modules/providers/desktop"
	remindersdesktop "github.com/sailry/sailry-harness/modules/reminders/desktop"
	runtime "github.com/sailry/sailry-harness/modules/runtime/desktop"
	scheduledtasksdesktop "github.com/sailry/sailry-harness/modules/scheduled-tasks/desktop"
	skills "github.com/sailry/sailry-harness/modules/skills/desktop"
	statisticsdesktop "github.com/sailry/sailry-harness/modules/statistics/desktop"
	teams "github.com/sailry/sailry-harness/modules/teams/desktop"
	websearch "github.com/sailry/sailry-harness/modules/web-search/desktop"
)

// HarnessModules returns the ordered desktop modules shipped with Harness.
// It defaults to Bot without Projects so products such as Sailry Work assemble
// with zero Projects UI, while Sailry Code explicitly adds modules/projects.
func HarnessModules() []shell.Module {
	return []shell.Module{
		func(a *shell.Assembly) { a.DefaultPage = botdesktop.PageID },
		botdesktop.Register(),
		scheduledtasksdesktop.Register, remindersdesktop.Register, statisticsdesktop.Register,
		market.Register,
		providerstatusdesktop.Register,
		providers.Register, connectors.Register, teams.Register, skills.Register,
		knowledge.Register, memory.Register, media.Register, decision.Register,
		websearch.Register, browser.Register, computer.Register,
		connections.Register, hooks.Register, runtime.Register, ocr.Register,
	}
}

// Harness returns the module contributions for an official Desktop window.
func Harness() shell.Assembly {
	return shell.Assemble(HarnessModules()...)
}
