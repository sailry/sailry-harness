package node

import (
	"context"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
)

type Assembly = moduleapi.Assembly
type DefaultPlugin = plugins.DefaultPackage

type Module = moduleapi.Module

// ModelContextProvider supplies data exclusively to the executing model.
type ModelContextProvider = moduleapi.ModelContextProvider
type PackageSourceProvider = moduleapi.PackageSourceProvider

type Host = moduleapi.Host

type CommandPolicy = moduleapi.CommandPolicy
type CommandPolicies = moduleapi.CommandPolicies
type CommandHandler = moduleapi.CommandHandler

type ModuleService = moduleapi.ModuleService
type ModuleServiceProvider = moduleapi.ModuleServiceProvider
type ProfileModuleService = moduleapi.ProfileModuleService
type EventModuleService = moduleapi.EventModuleService
type DiscussionToolProvider = moduleapi.DiscussionToolProvider
type ConversationHistoryProvider = moduleapi.ConversationHistoryProvider
type DirectoryDiscussionProvider = moduleapi.DirectoryDiscussionProvider
type DirectoryDiscussion = store.DirectoryDiscussion
type GroupTaskAssignment = store.GroupTaskAssignment
type TaskDeliveryPost = moduleapi.TaskDeliveryPost

const (
	DirectoryRole = store.DirectoryRole
	DirectoryTeam = store.DirectoryTeam
)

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
