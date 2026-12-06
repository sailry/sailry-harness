package node

import (
	"context"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/host"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
)

type Assembly = moduleapi.Assembly
type Subscription = link.Subscription
type Link = link.Link
type Transfers = files.Transfers
type HostInstallations = host.Installations
type ProjectRemoval = store.ProjectRemoval
type DefaultPlugin = plugins.DefaultPackage

type Module = moduleapi.Module
type SchemaExtension = moduleapi.SchemaExtension

// ModelContextProvider supplies data exclusively to the executing model.
type ModelContextProvider = moduleapi.ModelContextProvider
type PackageSourceProvider = moduleapi.PackageSourceProvider

type Host = moduleapi.Host
type ModuleDB = moduleapi.ModuleDB
type ToolHost = moduleapi.ToolHost
type StorageHost = moduleapi.StorageHost
type TurnHost = moduleapi.TurnHost
type WakeHost = moduleapi.WakeHost
type RosterHost = moduleapi.RosterHost
type ConnectorHost = moduleapi.ConnectorHost
type RuntimeHost = moduleapi.RuntimeHost

type CommandPolicy = moduleapi.CommandPolicy
type CommandPolicies = moduleapi.CommandPolicies
type CommandHandler = moduleapi.CommandHandler

type ModuleService = moduleapi.ModuleService
type ModuleServiceProvider = moduleapi.ModuleServiceProvider
type ProfileModuleService = moduleapi.ProfileModuleService
type EventModuleService = moduleapi.EventModuleService
type TopicHandler = moduleapi.TopicHandler
type ProjectRemovalHook = moduleapi.ProjectRemovalHook
type CommandObserver = moduleapi.CommandObserver
type DiscussionToolProvider = moduleapi.DiscussionToolProvider
type ConversationHistoryProvider = moduleapi.ConversationHistoryProvider
type DirectoryDiscussionProvider = moduleapi.DirectoryDiscussionProvider
type DirectoryDiscussion = store.DirectoryDiscussion
type GroupTaskAssignment = store.GroupTaskAssignment
type TaskDeliveryPost = moduleapi.TaskDeliveryPost
type SessionContextStats = moduleapi.SessionContextStats
type SessionBotSwitch = moduleapi.SessionBotSwitch
type SessionHandoffHost = moduleapi.SessionHandoffHost
type ProjectTaskSessionHandoffHost = moduleapi.ProjectTaskSessionHandoffHost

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
