// Package desktop selects the modules shipped with Harness.
package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

// HarnessModules returns the ordered desktop modules shipped with Harness.
// It defaults to Bot without Projects so products such as Sailry Work assemble
// with zero Projects UI, while Sailry Code explicitly adds modules/projects.
func HarnessModules() []shell.Module {
	return append(botModules(), SupplementalModules()...)
}

// SupplementalModules supplies the rest of the desktop preset in registration
// order. Products can choose a landing page and register a configured Bot once.
func SupplementalModules() []shell.Module {
	var modules []shell.Module
	modules = appendScheduledTasks(modules)
	modules = appendReminders(modules)
	modules = appendStatistics(modules)
	modules = appendMarket(modules)
	modules = appendProviderStatus(modules)
	modules = appendProviders(modules)
	modules = appendConnectors(modules)
	modules = appendTeams(modules)
	modules = appendSkills(modules)
	modules = appendKnowledge(modules)
	modules = appendMemory(modules)
	modules = appendMedia(modules)
	modules = appendSpeech(modules)
	modules = appendDecision(modules)
	modules = appendWebSearch(modules)
	modules = appendBrowser(modules)
	modules = appendComputer(modules)
	modules = appendConnections(modules)
	modules = appendHooks(modules)
	modules = appendRuntime(modules)
	modules = appendOcr(modules)
	return modules
}

// Harness returns the module contributions for an official Desktop window.
func Harness() shell.Assembly {
	return shell.Assemble(HarnessModules()...)
}
