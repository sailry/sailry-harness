package node

import (
	"context"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
)

type Assembly = moduleapi.Assembly
type DefaultPlugin = plugins.DefaultPackage

type Module = moduleapi.Module
type PackageSourceProvider = moduleapi.PackageSourceProvider

type Host = moduleapi.Host

type ModuleService = moduleapi.ModuleService
type ModuleServiceProvider = moduleapi.ModuleServiceProvider
type ProfileModuleService = moduleapi.ProfileModuleService
type EventModuleService = moduleapi.EventModuleService
type DiscussionToolProvider = moduleapi.DiscussionToolProvider
type ConversationHistoryProvider = moduleapi.ConversationHistoryProvider

func ServiceFor(host Host, module string) (ModuleService, bool) {
	return moduleapi.ServiceFor(host, module)
}

// ModuleCallEnvironment returns the execution Host during OpenModuleService and
// Call. During a controller Call the path is the authorized project directory;
// during OpenModuleService the path is empty. Agent tools receive their host and
// worktree through ToolsForTurn.
func ModuleCallEnvironment(ctx context.Context) (Host, string, bool) {
	return moduleapi.ModuleCallEnvironment(ctx)
}

func HarnessAssembly() Assembly { return hostassembly.Harness() }
