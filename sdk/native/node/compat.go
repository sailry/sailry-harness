// Package node retains the original combined Node SDK, including the default
// Harness preset. For selective builds, import sdk/native/node/api for module
// contracts and sdk/native/node/runtime for an embedded Node. Only import
// sdk/native/node/harness when the shipped feature preset is wanted.
package node

import (
	"context"
	"encoding/json"
	"io/fs"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/sdk/native/node/api"
	"github.com/sailry/sailry-harness/sdk/native/node/harness"
	"github.com/sailry/sailry-harness/sdk/native/node/runtime"
)

// These two interfaces were originally declared in this package. Keep their
// named type identities for callers that use reflection.
type AttachmentHost api.AttachmentHost
type OCRHost api.OCRHost

type (
	Assembly                              = api.Assembly
	Subscription                          = api.Subscription
	Link                                  = api.Link
	Transfers                             = api.Transfers
	HostInstallations                     = api.HostInstallations
	ProjectRemoval                        = api.ProjectRemoval
	DefaultPlugin                         = api.DefaultPlugin
	Module                                = api.Module
	SchemaExtension                       = api.SchemaExtension
	ModelContextProvider                  = api.ModelContextProvider
	PackageSourceProvider                 = api.PackageSourceProvider
	Host                                  = api.Host
	ModuleDB                              = api.ModuleDB
	ToolHost                              = api.ToolHost
	StorageHost                           = api.StorageHost
	TurnHost                              = api.TurnHost
	WakeHost                              = api.WakeHost
	RosterHost                            = api.RosterHost
	ConnectorHost                         = api.ConnectorHost
	RuntimeHost                           = api.RuntimeHost
	OCRProvider                           = api.OCRProvider
	CommandPolicy                         = api.CommandPolicy
	CommandPolicies                       = api.CommandPolicies
	CommandHandler                        = api.CommandHandler
	ModuleService                         = api.ModuleService
	ModuleServiceProvider                 = api.ModuleServiceProvider
	ProfileModuleService                  = api.ProfileModuleService
	EventModuleService                    = api.EventModuleService
	TopicHandler                          = api.TopicHandler
	ProjectRemovalHook                    = api.ProjectRemovalHook
	CommandObserver                       = api.CommandObserver
	DiscussionToolProvider                = api.DiscussionToolProvider
	ConversationHistoryProvider           = api.ConversationHistoryProvider
	DirectoryDiscussionProvider           = api.DirectoryDiscussionProvider
	DirectoryDiscussion                   = api.DirectoryDiscussion
	GroupTaskAssignment                   = api.GroupTaskAssignment
	TaskDeliveryPost                      = api.TaskDeliveryPost
	SessionContextStats                   = api.SessionContextStats
	SessionBotSwitch                      = api.SessionBotSwitch
	SessionHandoffHost                    = api.SessionHandoffHost
	ProjectTaskSessionHandoffHost         = api.ProjectTaskSessionHandoffHost
	TaskEventSink                         = api.TaskEventSink
	ChannelAdapter                        = api.ChannelAdapter
	ProjectTaskWorkObserver               = api.ProjectTaskWorkObserver
	ConfigurationSyncParticipant          = api.ConfigurationSyncParticipant
	ConfigurationReader                   = api.ConfigurationReader
	ConfigurationWriter                   = api.ConfigurationWriter
	ConfigurationValue                    = api.ConfigurationValue
	ConnectorAccountSummary               = api.ConnectorAccountSummary
	HTTPRequest                           = api.HTTPRequest
	HTTPResponse                          = api.HTTPResponse
	ManagedModelSpec                      = api.ManagedModelSpec
	ManagedProviderSpec                   = api.ManagedProviderSpec
	ManagedModelRequest                   = api.ManagedModelRequest
	ManagedModelExecution                 = api.ManagedModelExecution
	ManagedModelRuntime                   = api.ManagedModelRuntime
	ManagedModelRuntimeFunc               = api.ManagedModelRuntimeFunc
	ManagedModelHost                      = api.ManagedModelHost
	MarketKind                            = api.MarketKind
	MarketSourceDescriptor                = api.MarketSourceDescriptor
	MarketSourceSpec                      = api.MarketSourceSpec
	MarketSourceRegistry                  = api.MarketSourceRegistry
	MarketSourceHost                      = api.MarketSourceHost
	BotCatalogListing                     = api.BotCatalogListing
	BotCatalogEntry                       = api.BotCatalogEntry
	BotCatalogLocale                      = api.BotCatalogLocale
	RoleSkill                             = api.RoleSkill
	RoleSkillLocale                       = api.RoleSkillLocale
	PluginCatalogPage                     = api.PluginCatalogPage
	PluginCatalogEntry                    = api.PluginCatalogEntry
	PluginCatalogVersion                  = api.PluginCatalogVersion
	PluginCatalogReleaseNotes             = api.PluginCatalogReleaseNotes
	PluginDesktopNavigation               = api.PluginDesktopNavigation
	PluginCompatibility                   = api.PluginCompatibility
	PluginAction                          = api.PluginAction
	PluginCategory                        = api.PluginCategory
	PluginTint                            = api.PluginTint
	MediaHost                             = api.MediaHost
	CapabilityMediaHost                   = api.CapabilityMediaHost
	MediaOptionsHost                      = api.MediaOptionsHost
	ProjectTaskWorkPublisher              = api.ProjectTaskWorkPublisher
	ProjectTaskFollowUpHost               = api.ProjectTaskFollowUpHost
	ProjectTaskStopHost                   = api.ProjectTaskStopHost
	WorkSourcePlugin                      = api.WorkSourcePlugin
	PluginWebSocketSpec                   = api.PluginWebSocketSpec
	PluginWebSocketStatus                 = api.PluginWebSocketStatus
	WorkSourcePluginHost                  = api.WorkSourcePluginHost
	TurnCompletionEvent                   = api.TurnCompletionEvent
	TurnCompletionObserver                = api.TurnCompletionObserver
	ProjectOutputEvent                    = api.ProjectOutputEvent
	ProjectOutputObserver                 = api.ProjectOutputObserver
	SessionTranscriptEntry                = api.SessionTranscriptEntry
	SessionTranscriptHost                 = api.SessionTranscriptHost
	SessionArtifactHost                   = api.SessionArtifactHost
	ProjectTaskTranscriptHost             = api.ProjectTaskTranscriptHost
	PendingSessionApproval                = api.PendingSessionApproval
	SessionApprovalHost                   = api.SessionApprovalHost
	ApprovalPendingEvent                  = api.ApprovalPendingEvent
	ApprovalPendingObserver               = api.ApprovalPendingObserver
	ConversationModeInfo                  = api.ConversationModeInfo
	ConversationModeHost                  = api.ConversationModeHost
	WorkspaceCommandHost                  = api.WorkspaceCommandHost
	WorkspaceRequestHost                  = api.WorkspaceRequestHost
	WorkDeliveryEvent                     = api.WorkDeliveryEvent
	RawEvent                              = api.RawEvent
	EventOption                           = api.EventOption
	EventBus                              = api.EventBus
	IsolatedProjectTaskFollowUpHost       = api.IsolatedProjectTaskFollowUpHost
	ProjectTaskFollowUpPermissionProvider = api.ProjectTaskFollowUpPermissionProvider
	Node                                  = runtime.Node
	Options                               = runtime.Options
	DatabaseOperation                     = api.DatabaseOperation
	WorkspaceExtension                    = api.WorkspaceExtension
	ProcessCredential                     = api.ProcessCredential
	ProcessCommandBinding                 = api.ProcessCommandBinding
	ProcessCredentialLookup               = api.ProcessCredentialLookup
	GitOptions                            = api.GitOptions
	GitRunner                             = api.GitRunner
	GitCommandResult                      = api.GitCommandResult
	WorkspaceOptions                      = api.WorkspaceOptions
	WorkspaceRuntime                      = api.WorkspaceRuntime
	WorkspaceBinder                       = api.WorkspaceBinder
	WorkspaceFactory[T any]               = api.WorkspaceFactory[T]
	WorkspaceBindings                     = api.WorkspaceBindings
	PreparedWorktree                      = api.PreparedWorktree
	WorkspaceCommand                      = api.WorkspaceCommand
	WorkspaceLock                         = api.WorkspaceLock
	WorkspaceCommandScope                 = api.WorkspaceCommandScope
	ProjectWorktree                       = api.ProjectWorktree
	ProjectSourcePreparer                 = api.ProjectSourcePreparer
	RepositoryWatch                       = api.RepositoryWatch
	RepositoryWatchFilter                 = api.RepositoryWatchFilter
	BuiltInSkill                          = api.BuiltInSkill
	SkillProvider                         = api.SkillProvider
	SpeechHost                            = api.SpeechHost
	SpeechModelHost                       = api.SpeechModelHost
	SpeechReferenceHost                   = api.SpeechReferenceHost
	StandingApprovalID                    = api.StandingApprovalID
	StandingApprovalScope                 = api.StandingApprovalScope
	StandingApproval                      = api.StandingApproval
	AgentInvocation                       = api.AgentInvocation
	Tool                                  = api.Tool
	ToolResult                            = api.ToolResult
	ToolRequest                           = api.ToolRequest
	PromptPart                            = api.PromptPart
	ToolMeta                              = api.ToolMeta
	ToolSpec                              = api.ToolSpec
	CatalogSpec                           = api.CatalogSpec
	WorkspaceToolConfig                   = api.WorkspaceToolConfig
	ScopedToolConfig                      = api.ScopedToolConfig
	ProjectTaskBoard                      = api.ProjectTaskBoard
	ProjectWorkDefaultsProvider           = api.ProjectWorkDefaultsProvider
	ProjectTaskBoardWriteObserver         = api.ProjectTaskBoardWriteObserver
	ProjectTaskBoardStarter               = api.ProjectTaskBoardStarter
	ProjectTaskBoardStartGuard            = api.ProjectTaskBoardStartGuard
	ProjectTaskBoardRecorder              = api.ProjectTaskBoardRecorder
	ProjectTaskBoardItemRecorder          = api.ProjectTaskBoardItemRecorder
	ProjectTaskBoardScope                 = api.ProjectTaskBoardScope
	ProjectTaskOwnerChoice                = api.ProjectTaskOwnerChoice
	ConnectionToolConfig                  = api.ConnectionToolConfig
	ProjectSession                        = api.ProjectSession
	ProjectTaskProposalReader             = api.ProjectTaskProposalReader
	DispatchProvider                      = api.DispatchProvider
	WakeProvider                          = api.WakeProvider
	WakeMissedPolicy                      = api.WakeMissedPolicy
	WakeEvent                             = api.WakeEvent
	WakeSchedule                          = api.WakeSchedule
	TurnOrigin                            = api.TurnOrigin
	ModuleSessionStart                    = api.ModuleSessionStart
	ModuleTurn                            = api.ModuleTurn
	TaskTurnPermissionHost                = api.TaskTurnPermissionHost
	TaskTurnGuidanceHost                  = api.TaskTurnGuidanceHost
)

const (
	DirectoryRole                 = api.DirectoryRole
	DirectoryTeam                 = api.DirectoryTeam
	ConnectorHTTPDefaultTimeout   = api.ConnectorHTTPDefaultTimeout
	ConnectorHTTPMaxTimeout       = api.ConnectorHTTPMaxTimeout
	ConnectorHTTPMaxRequestBytes  = api.ConnectorHTTPMaxRequestBytes
	ConnectorHTTPMaxResponseBytes = api.ConnectorHTTPMaxResponseBytes
	MarketKindPlugins             = api.MarketKindPlugins
	MarketKindSkills              = api.MarketKindSkills
	MarketKindThemes              = api.MarketKindThemes
	MarketKindBots                = api.MarketKindBots
	EventTurnCompleted            = api.EventTurnCompleted
	EventChannelWSStatus          = api.EventChannelWSStatus
	EventWorkDeliveryQueued       = api.EventWorkDeliveryQueued
	WorkspaceLockEffect           = api.WorkspaceLockEffect
	WorkspaceLockLocal            = api.WorkspaceLockLocal
	WorkspaceLockChange           = api.WorkspaceLockChange
	MaxProjectSessions            = api.MaxProjectSessions
	WakeMissedSkip                = api.WakeMissedSkip
	WakeMissedCoalesce            = api.WakeMissedCoalesce
)

var (
	NewEventBus  = api.NewEventBus
	ListenerName = api.ListenerName
	Priority     = api.Priority
	Isolate      = api.Isolate
)

// HarnessAssembly returns the default Harness host assembly.
func HarnessAssembly() Assembly { return harness.Assembly() }

func ServiceFor(host Host, module string) (ModuleService, bool) { return api.ServiceFor(host, module) }

func ModuleCallEnvironment(ctx context.Context) (Host, string, bool) {
	return api.ModuleCallEnvironment(ctx)
}

func DefaultPluginCatalogEntry() PluginCatalogEntry { return api.DefaultPluginCatalogEntry() }

func StartWithOptions(ctx context.Context, path string, options Options) (*Node, error) {
	return runtime.StartWithOptions(ctx, path, options)
}

func IsLocalProcessOwner(ctx context.Context) bool { return api.IsLocalProcessOwner(ctx) }

func WorkspaceDirectory(path string) (string, error) { return api.WorkspaceDirectory(path) }

func VerifyWorktreeMembership(ctx context.Context, root, path string) error {
	return api.VerifyWorktreeMembership(ctx, root, path)
}

func ManagedWorktreePath(projectRoot string, id protocol.WorktreeID) string {
	return api.ManagedWorktreePath(projectRoot, id)
}

func AuthorizeCommand(ctx context.Context, host Host, caller protocol.NodeID, request protocol.Request) error {
	return api.AuthorizeCommand(ctx, host, caller, request)
}

func LoadBuiltInSkill(tree fs.FS, pkg, name string) (BuiltInSkill, error) {
	return api.LoadBuiltInSkill(tree, pkg, name)
}

func NormalizeProjectTaskArguments(raw json.RawMessage) json.RawMessage {
	return api.NormalizeProjectTaskArguments(raw)
}

func FileReadMetadata(worktree protocol.WorktreeID, revisions map[string]string) *map[string]json.RawMessage {
	return api.FileReadMetadata(worktree, revisions)
}

func LoadCatalog(raw []byte) (CatalogSpec, error) { return api.LoadCatalog(raw) }

func BuildCustomTool(spec ToolSpec, instruction string, execute func(context.Context, ToolRequest) ToolResult) (Tool, error) {
	return api.BuildCustomTool(spec, instruction, execute)
}
