// Package host selects the compile-time native Node modules shipped with
// Harness. It never acquires Desktop or renderer dependencies.
package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
)

// Harness returns the native Node assembly shared by Harness hosts.
func Harness() moduleapi.Assembly {
	return moduleapi.Assembly{
		BundledDefaults: []plugins.DefaultPackage{},
		Modules:         append(botModules(), SupplementalModules()...),
	}
}

// SupplementalModules returns the host preset contributions other than Bot.
// Products that configure Bot register it explicitly in the desired order.
func SupplementalModules() []moduleapi.Module {
	var modules []moduleapi.Module
	modules = appendFiles(modules)
	modules = appendBrief(modules)
	modules = appendOcr(modules)
	modules = appendMedia(modules)
	modules = appendAIDecision(modules)
	modules = appendAIKnowledge(modules)
	modules = appendAISpeech(modules)
	modules = appendWebSearch(modules)
	modules = appendMemory(modules)
	modules = appendBrowser(modules)
	modules = appendComputer(modules)
	modules = appendProviderStatus(modules)
	modules = appendScheduledTasks(modules)
	modules = appendReminders(modules)
	return modules
}
