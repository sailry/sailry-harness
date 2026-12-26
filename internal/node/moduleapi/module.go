// Package moduleapi defines the compile-time contract between the Node runtime
// and optional native feature modules under modules/*/node.
//
// Core packages never import concrete feature modules; an explicit assembly
// package (such as internal/assembly/host) constructs an Assembly and passes it
// to node.StartWithOptions.
package moduleapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/host"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ToolMeta describes presentation, grouping, localized display metadata and
// legacy package-alias resolution for one native module tool.
type ToolMeta struct {
	Name          string                    `json:"name"`
	LegacyPackage string                    `json:"legacy_package,omitempty"`
	LegacyServer  string                    `json:"legacy_server,omitempty"`
	LegacyName    string                    `json:"legacy_name,omitempty"`
	Presentation  protocol.ToolPresentation `json:"presentation,omitempty"`
	Grouping      protocol.ToolGrouping     `json:"grouping,omitempty"`
	Display       *protocol.ToolDisplay     `json:"display,omitempty"`
}

// LegacyAlias returns the canonical alias formerly generated when this tool was
// owned by a bundled plugin package (or plugin MCP server), or an empty string
// if none applies.
func (m ToolMeta) LegacyAlias() string {
	if m.LegacyPackage == "" {
		return ""
	}
	name := m.LegacyName
	if name == "" {
		name = m.Name
	}
	if m.LegacyServer != "" {
		return mcp.Alias(m.LegacyPackage, m.LegacyServer, name)
	}
	return operations.Alias(m.LegacyPackage, name)
}

// ToolSpec holds the declarative metadata of one native module tool, typically
// embedded as JSON in the module package.
type ToolSpec struct {
	Name              string                                `json:"name"`
	LegacyPackage     string                                `json:"legacy_package,omitempty"`
	LegacyServer      string                                `json:"legacy_server,omitempty"`
	LegacyName        string                                `json:"legacy_name,omitempty"`
	Description       string                                `json:"description"`
	Operation         protocol.ToolOperation                `json:"operation,omitempty"`
	Action            string                                `json:"action,omitempty"`
	Parameters        json.RawMessage                       `json:"parameters"`
	Initial           bool                                  `json:"initial,omitempty"`
	ReadOnly          bool                                  `json:"read_only,omitempty"`
	Concurrent        bool                                  `json:"concurrent,omitempty"`
	StreamRead        bool                                  `json:"stream_read,omitempty"`
	DiscussionAllowed bool                                  `json:"discussion_allowed,omitempty"`
	Contexts          []protocol.PluginConversationResource `json:"contexts,omitempty"`
	Platforms         []string                              `json:"platforms,omitempty"`
	Presentation      protocol.ToolPresentation             `json:"presentation,omitempty"`
	Grouping          protocol.ToolGrouping                 `json:"grouping,omitempty"`
	Display           *protocol.ToolDisplay                 `json:"display,omitempty"`
}

// CatalogSpec pairs optional module-level instructions with its tool specs.
type CatalogSpec struct {
	Instructions string     `json:"instructions,omitempty"`
	Tools        []ToolSpec `json:"tools"`
}

// LoadCatalog decodes an embedded module tool catalog and fills default policy,
// presentation and grouping values.
func LoadCatalog(raw []byte) (CatalogSpec, error) {
	var catalog CatalogSpec
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return catalog, err
	}
	for i := range catalog.Tools {
		tool := &catalog.Tools[i]
		if tool.Operation != "" && !tool.ReadOnly && !tool.Concurrent {
			tool.ReadOnly, tool.Concurrent = operations.Policy(tool.Operation)
		}
		if tool.Presentation == "" {
			tool.Presentation = protocol.ToolPresentationSummary
		}
		if tool.Grouping == "" {
			tool.Grouping = protocol.ToolGroupingSequence
		}
	}
	return catalog, nil
}

// Available reports whether this tool can be offered in the captured turn.
func (s ToolSpec) Available(inv *contract.AgentInvocation) bool {
	if contract.DiscussionOnly(inv.Session) && !inv.FullConversationTools && !contract.GroupChatOperation(s.Operation) {
		return false
	}
	if len(s.Platforms) > 0 && !slices.Contains(s.Platforms, runtime.GOOS) {
		return false
	}
	if !protocol.ToolContextAvailable(s.Contexts, inv.Worktree.Project, inv.Turn.Config) {
		return false
	}
	if inv.Turn.Config.Resource != nil && inv.Turn.Config.Assistant == nil && len(s.Contexts) == 0 &&
		!strings.HasPrefix(string(s.Operation), "artifacts.") {
		return false
	}
	return true
}

// Meta converts this specification to its static presentation metadata.
func (s ToolSpec) Meta() ToolMeta {
	presentation := s.Presentation
	if presentation == "" {
		presentation = protocol.ToolPresentationSummary
	}
	grouping := s.Grouping
	if grouping == "" {
		grouping = protocol.ToolGroupingSequence
	}
	return ToolMeta{
		Name:          s.Name,
		LegacyPackage: s.LegacyPackage,
		LegacyServer:  s.LegacyServer,
		LegacyName:    s.LegacyName,
		Presentation:  presentation,
		Grouping:      grouping,
		Display:       s.Display,
	}
}

// SearchLabels returns sorted, deduplicated display labels for tool_search.
func (s ToolSpec) SearchLabels() []string {
	if s.Display == nil {
		return nil
	}
	labels := []string{s.Display.Label}
	for _, label := range s.Display.Locales {
		labels = append(labels, label)
	}
	slices.Sort(labels)
	return slices.Compact(labels)
}

// LegacyAlias returns the former plugin-scoped alias for this tool, if any.
func (s ToolSpec) LegacyAlias() string {
	return s.Meta().LegacyAlias()
}

// WorkspaceToolConfig configures one native tool backed by a workspace operation.
type WorkspaceToolConfig struct {
	// FileWritePaths declares that preparation preserves the file targets in the operation arguments.
	FileWritePaths bool
	// ArtifactPackage identifies the compile-time owner of a session artifact operation.
	ArtifactPackage protocol.PluginReference
	Spec            ToolSpec
	Instruction     string
	TurnInstruction prompt.Part
	ContextParts    []string
	PrepareArgs     func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)
	FormatResult    func(ctx context.Context, args json.RawMessage, result toolapi.ToolResult) toolapi.ToolResult
}

// ScopedToolConfig configures one native tool backed by a scoped Node operation.
// Project task operations use the invocation's session and turn as their source.
// Modules opt in by registering tools; declaring an operation does not expose it.
type ScopedToolConfig struct {
	Spec            ToolSpec
	Instruction     string
	TurnInstruction prompt.Part
	PrepareArgs     func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)
	// ProjectTaskBoard serves native card operations. It is not a replacement for
	// the Node's approved project execution path.
	ProjectTaskBoard ProjectTaskBoard
	// ProjectTaskAutonomy reads the owner's saved policy for the exact project
	// of a board mutation in the native manager conversation. A false result
	// requires a one-time confirmation; errors refuse the operation.
	ProjectTaskAutonomy func(protocol.ProjectID) (bool, error)
	// AllowStandingApproval opts this tool invocation into matching active
	// user-created standing approval grants. Defaults to false: unless explicitly
	// set to true, matching standing grants are ignored and the tool call keeps
	// its one-time user approval prompt.
	AllowStandingApproval bool
	// ExecutorModel names a project's default executor model for
	// project_tasks.start. The executor runs on the selected team's or role's
	// bound model when it has one, otherwise on this model, otherwise on the
	// Node default. A nil func or a nil result keeps the Node default.
	ExecutorModel func(project protocol.ProjectID) *protocol.RoleModel
	// ExecutorPermission selects the execution permission (ask, project, full)
	// for project work started by project_tasks.start. A nil func or a nil
	// result keeps the default project work policy.
	ExecutorPermission func(project protocol.ProjectID) *protocol.Permission
}

// ProjectSession is a read-only view of one conversation in a project: the
// session with its activity and the leading text of its latest public
// assistant reply.
type ProjectSession struct {
	Session protocol.Session
	Reply   string
}

// MaxProjectSessions bounds one Host.ListProjectSessions call.
const MaxProjectSessions = 32

// ProjectWorkDefaultsProvider is optionally implemented by a Module to supply
// fallback executor model and execution permission when board work starts
// directly via start_project_task.
type ProjectWorkDefaultsProvider interface {
	ProjectWorkDefaults(ctx context.Context, host Host, input protocol.StartProjectTaskInput) (*protocol.RoleModel, *protocol.Permission)
}

// ProjectTaskBoard delegates card storage to the assembled product while Node
// retains source, project and recipient authorization. It is native-only.
type ProjectTaskBoard interface {
	CreateTodo(context.Context, ProjectTaskBoardScope, protocol.CreateProjectTodoInput) (any, error)
	AssignOwner(context.Context, ProjectTaskBoardScope, protocol.AssignProjectTaskOwnerInput) (any, error)
	ReadProject(context.Context, ProjectTaskBoardScope, protocol.ReadProjectTaskInput) (any, error)
	// CheckStart recognizes a work ID in the selected project without writing it.
	CheckStart(context.Context, ProjectTaskBoardScope, protocol.RequestID) (bool, error)
}

// ProjectTaskBoardWriteObserver can publish to conversations after the node
// releases the publication lock. The result is the board's own return value.
// A creation has no previous revision.
type ProjectTaskBoardWriteObserver interface {
	AfterProjectTaskBoardWrite(ctx context.Context, result any, previousRevision uint64)
}

// ProjectTaskBoardStarter is optionally implemented by a ProjectTaskBoard so a
// Bot can start an existing board card by (item, revision) even when the card
// does not yet hold a work_id, without creating a duplicate card.
//
// Contract:
//   - CheckCardStart runs while Node holds LockPublication and a SQLite write
//     transaction; implementations must be read-only and must never call back
//     into Node writes (such as Host.PublishNotification) while holding board
//     locks.
//   - BindCardStart runs post-commit outside Node locks and must succeed
//     idempotently on replay when the card is already bound to work.ID, even
//     after its revision has advanced.
type ProjectTaskBoardStarter interface {
	// CheckCardStart validates (item, revision) read-only prior to approval and
	// returns any existing work_id already reserved by that card.
	CheckCardStart(ctx context.Context, scope ProjectTaskBoardScope, item, revision uint64, task *protocol.RequestID) (protocol.RequestID, error)
	// BindCardStart attaches the confirmed Node execution work to the board card
	// after StartProjectTask commits and reports whether card state changed.
	BindCardStart(ctx context.Context, scope ProjectTaskBoardScope, item, revision uint64, work protocol.ProjectTaskWork) (bool, error)
}

// ProjectTaskBoardStartGuard optionally fences an authorized card between
// preflight and binding. Its context is passed to BindCardStart. The guard
// runs inside admission and must never call back into Node storage.
type ProjectTaskBoardStartGuard interface {
	GuardCardStart(context.Context, ProjectTaskBoardScope, uint64) (context.Context, func(), error)
}

// ProjectTaskBoardRecorder projects a newly dispatched task on a product's
// board before the committed execution is published. The work ID is stable
// across retries and implementations must accept already-recorded work.
type ProjectTaskBoardRecorder interface {
	RecordStartedWork(context.Context, ProjectTaskBoardScope, protocol.ProjectTaskWork) (bool, error)
}

// ProjectTaskBoardItemRecorder extends ProjectTaskBoardRecorder by also
// returning the numeric board card ID assigned to the dispatched work so tool
// callers can immediately link the task card.
type ProjectTaskBoardItemRecorder interface {
	RecordStartedWorkItem(context.Context, ProjectTaskBoardScope, protocol.ProjectTaskWork) (uint64, bool, error)
}

// ProjectTaskBoardScope identifies the authorized local profile and project.
// Team and role choices are populated only when reading the board.
type ProjectTaskBoardScope struct {
	ProfileDir string
	Node       protocol.NodeID
	Project    protocol.ProjectID
	Teams      []ProjectTaskOwnerChoice
	Roles      []ProjectTaskOwnerChoice
}

type ProjectTaskOwnerChoice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision uint64 `json:"revision"`
}

// ConnectionToolConfig configures one native tool backed by a database or SSH
// connection operation.
type ConnectionToolConfig struct {
	Spec            ToolSpec
	Instruction     string
	TurnInstruction prompt.Part
	Captured        []protocol.ConnectionResource
	PrepareArgs     func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)
	FormatResult    func(ctx context.Context, preparedArgs json.RawMessage, result toolapi.ToolResult) toolapi.ToolResult
}

// BrowserToolConfig configures one built-in controller browser tool.
type BrowserToolConfig struct {
	Spec         ToolSpec
	Instruction  string
	PluginGate   string
	PrepareArgs  func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)
	FormatResult func(ctx context.Context, result toolapi.ToolResult) toolapi.ToolResult
}

// ExternalBrowserToolConfig configures one managed Chromium browser tool.
type ExternalBrowserToolConfig struct {
	Spec         ToolSpec
	Instruction  string
	Close        func() error
	PrepareArgs  func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)
	FormatResult func(ctx context.Context, result toolapi.ToolResult) toolapi.ToolResult
}

// Host exposes narrowly scoped Node execution services to native modules.
type TaskDeliveryPost = contract.TaskDeliveryPost

// ModuleDB exposes a dedicated Turso/SQLite database handle owned by a native
// module under <profile>/storage/modules/<namespace>.turso.
type ModuleDB interface {
	Read(ctx context.Context, fn func(*sql.Conn) error) error
	Write(ctx context.Context, fn func(*sql.Conn) error) error
	WriteSequence() uint64
}

// ToolHost exposes agent tool construction, local model/connection discovery,
// browser/computer capabilities, and plugin inspection to native modules.
type ToolHost interface {
	WorkspaceTool(inv *contract.AgentInvocation, cfg WorkspaceToolConfig) (toolapi.Tool, error)
	ScopedTool(inv *contract.AgentInvocation, cfg ScopedToolConfig) (toolapi.Tool, error)
	ConnectionTool(inv *contract.AgentInvocation, cfg ConnectionToolConfig) (toolapi.Tool, error)
	BrowserTool(inv *contract.AgentInvocation, cfg BrowserToolConfig) (toolapi.Tool, error)
	ExternalBrowserTool(inv *contract.AgentInvocation, cfg ExternalBrowserToolConfig) (toolapi.Tool, error)

	RunWorkspaceOperation(ctx context.Context, inv *contract.AgentInvocation, op protocol.ToolOperation, args json.RawMessage) (protocol.Output, error)
	ListLocalModels(ctx context.Context, kind protocol.ModelsKind) ([]protocol.ModelsLocalModel, error)

	ConnectionCatalog(ctx context.Context, inv *contract.AgentInvocation) (contract.ConnectionCatalog, error)
	CaptureConnectionTargets(inv *contract.AgentInvocation, targets []protocol.ConnectionResource)

	BrowserAvailable(inv *contract.AgentInvocation) bool
	ExternalBrowserAvailable() bool
	ExternalBrowserEnabled(ctx context.Context) (bool, error)
	ExternalBrowserCloseOnCancel(ctx context.Context, session protocol.SessionID) func() error

	ComputerEnabled(ctx context.Context) (bool, error)
	ConnectComputerMCP(ctx context.Context, inv *contract.AgentInvocation, catalog CatalogSpec) ([]toolapi.Tool, error)

	PluginCaptured(inv *contract.AgentInvocation, name string) (protocol.PluginReference, bool)
	PluginInstalled(ctx context.Context, name string) (installed bool, enabled bool, err error)
	// EnabledPackageNamesForAction lists compatible installed packages for this user.
	EnabledPackageNamesForAction(ctx context.Context, action string) ([]string, error)

	// AllowStandingApproval lets a write tool built with BuildCustomTool
	// (DiscussionAllowed, one-time approval) be approved by the calling
	// module's active standing grant for operation in project, consuming one
	// use, instead of prompting. Without a matching grant it still prompts.
	AllowStandingApproval(tool toolapi.Tool, operation protocol.ToolOperation, project protocol.ProjectID) (toolapi.Tool, error)
}

// StorageHost exposes plugin key/value storage, dispatch jobs, and dedicated
// per-module Turso/SQLite databases to native modules.
type StorageHost interface {
	PluginStorageGet(ctx context.Context, inv *contract.AgentInvocation, namespace, key string) (protocol.PluginStorageEntry, error)
	PluginStorageSearch(ctx context.Context, inv *contract.AgentInvocation, namespace string, query protocol.PluginStorageSearch) (protocol.PluginStorageSearchPage, error)
	PluginStorageTransaction(ctx context.Context, inv *contract.AgentInvocation, namespace string, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error)
	ConfigureStorageApproval(ctx context.Context, db *sql.Conn, turn protocol.TurnID, value protocol.ConversationApproval) (protocol.ConversationApproval, error)

	// Controller-scoped storage helpers for native module commands (outside an agent turn).
	StorageGet(ctx context.Context, namespace, key string) (protocol.PluginStorageEntry, error)
	StorageListKeys(ctx context.Context, namespace, prefix string, after *string, limit uint16) (protocol.PluginStoragePage, error)
	StorageSearch(ctx context.Context, namespace string, query protocol.PluginStorageSearch) (protocol.PluginStorageSearchPage, error)
	StorageTransaction(ctx context.Context, namespace string, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error)
	StorageDispatch(ctx context.Context, namespace string, action protocol.DispatchCommand) (protocol.DispatchOutput, error)
	StopDispatchTurn(ctx context.Context, namespace string, job protocol.JobID) error

	// Turn-scoped list/dispatch helpers for native module agent tools.
	PluginStorageListKeys(ctx context.Context, inv *contract.AgentInvocation, namespace, prefix string, after *string, limit uint16) (protocol.PluginStoragePage, error)
	PluginStorageDispatch(ctx context.Context, inv *contract.AgentInvocation, namespace string, action protocol.DispatchCommand) (protocol.DispatchOutput, error)

	// OpenModuleDB opens a dedicated Turso/SQLite database for namespace under
	// <profile>/storage/modules/<namespace>.turso.
	OpenModuleDB(ctx context.Context, namespace string) (ModuleDB, error)
	// PrepareDatabaseOperation resolves a saved database profile and credential
	// for an external database command.
	PrepareDatabaseOperation(ctx context.Context, command protocol.Command) (contract.DatabaseOperation, error)
}

// TurnHost exposes session/project access, turn orchestration, notifications,
// standing approvals, and cross-node command forwarding to native modules.
type TurnHost interface {
	LocalNodeID() protocol.NodeID
	Now() time.Time
	CurrentUser(ctx context.Context) (protocol.User, error)
	ProjectExists(ctx context.Context, id string) (bool, error)
	CheckProjectAccess(ctx context.Context, project protocol.ProjectID, manage bool) error
	CheckSessionAccess(ctx context.Context, session protocol.SessionID) error
	// StopSession stops the running turns of a session the current user may
	// access, as the session's stop button does. A session that is idle is
	// left as it is.
	StopSession(ctx context.Context, session protocol.SessionID) error
	ReadSession(ctx context.Context, session protocol.SessionID) (protocol.Session, error)
	// SessionCreationWatermark returns the current highest session CreationOrder
	// (0 when no sessions exist) so callers can verify a session was created
	// strictly after an earlier point without relying on wall-clock timestamps.
	SessionCreationWatermark(ctx context.Context) (uint64, error)
	ReadProjectCatalog(ctx context.Context) (protocol.ProjectsCatalog, error)
	LatestDirectorySession(ctx context.Context, namespace, kind, identity string) (protocol.SessionID, error)
	PostTaskDelivery(ctx context.Context, post TaskDeliveryPost) (bool, error)
	PublishNotification(ctx context.Context, draft protocol.NotificationDraft) (protocol.NotificationNotice, error)
	ResolveNotification(ctx context.Context, key string) error
	ResolveModel(ctx context.Context, model string, effort *protocol.Effort, config *protocol.SessionConfig) (protocol.SessionConfig, error)
	ForwardModuleCommand(ctx context.Context, target protocol.NodeID, command protocol.Command) (protocol.Output, error)

	StartModuleSession(ctx context.Context, req ModuleSessionStart) (protocol.SessionID, error)
	// QueueModuleTurn admits a turn into an existing session on the calling
	// module's behalf.
	//
	// Error-code contract for session lifecycle detection:
	//   - The ONLY error codes meaning "this session can no longer take turns"
	//     are protocol.ErrorCodeNotFound (the session does not exist or was
	//     removed) and protocol.ErrorCodeExpired (the session is archived).
	//   - protocol.ErrorCodeBusy is transient/re-entrant (for example, same-session
	//     re-entrant QueueModuleTurn from inside an active turn, or a full session
	//     queue) and is NEVER terminal.
	//   - protocol.ErrorCodeConflict is never returned as a terminal session-gone
	//     signal and must not be treated as one.
	QueueModuleTurn(ctx context.Context, req ModuleTurn) (protocol.TurnID, error)

	// ListStandingApprovals returns active standing approval grants scoped to
	// the calling module (and applicable to project when non-nil). Modules can
	// never create or revoke standing grants.
	ListStandingApprovals(ctx context.Context, project *protocol.ProjectID) ([]protocol.StandingApproval, error)

	// ListProjectSessions returns up to limit (at most MaxProjectSessions)
	// top-level conversations of project that the current user may access,
	// newest first. Subagent children are omitted.
	ListProjectSessions(ctx context.Context, project protocol.ProjectID, limit int) ([]ProjectSession, error)
}

// WakeHost exposes scheduled and event-driven wake orchestration to native modules.
type WakeHost interface {
	SetWakeSchedule(ctx context.Context, s WakeSchedule) (WakeSchedule, error)
	RemoveWakeSchedule(ctx context.Context, key string, expectedRevision uint64) error
	ListWakeSchedules(ctx context.Context, prefix string) ([]WakeSchedule, error)
	PublishWake(ctx context.Context, topic string, payload json.RawMessage, dedupeKey string) (protocol.EventID, error)
}

// RosterHost exposes role and team profile management to native modules.
type RosterHost interface {
	ListTeams(ctx context.Context) ([]protocol.TeamProfile, error)
	PutTeam(ctx context.Context, team protocol.TeamProfile, expectedRevision uint64) (protocol.TeamProfile, error)
	ListRoles(ctx context.Context) ([]protocol.RoleProfile, error)
	PutRole(ctx context.Context, role protocol.RoleProfile, expectedRevision uint64) (protocol.RoleProfile, error)
}

// ConnectorHost exposes external connector accounts and authenticated HTTP calls.
type ConnectorHost interface {
	ReadProviderAccountHTTP(ctx context.Context, provider protocol.ProviderID, expectedRevision uint64, namespace string, resolve func(protocol.Authentication) (protocol.PluginModelAuthEndpoint, bool)) (protocol.Authentication, protocol.PluginHttpResponse, error)
	ConnectorHTTP(ctx context.Context, account protocol.ConnectorAccountID, req HTTPRequest) (HTTPResponse, error)
	ListConnectorAccounts(ctx context.Context) ([]ConnectorAccountSummary, error)
}

// RuntimeHost exposes narrow Node runtime primitives to native module services.
type RuntimeHost interface {
	WorkspaceRoot(ctx context.Context, worktree protocol.WorktreeID, allowMissing bool) (string, error)
	TerminalEnvironment() []string
	SandboxTerminal(root string, command, environment []string) ([]string, []string, func(), error)
	ListWSLDistributions(ctx context.Context, env []string) ([]protocol.WslDistribution, error)
	Transfers() *files.Transfers
	HostInstallations() *host.Installations
	Link() *link.Link

	// Temporary Node-store bridge methods until Wave C4 moves module tables to ModuleDB.
	RecoverTerminals(ctx context.Context) error
	SaveTerminal(ctx context.Context, info protocol.TerminalInfo, notify bool) error
	ListWorktreeTerminals(ctx context.Context, worktree protocol.WorktreeID) ([]protocol.TerminalInfo, error)
	ListSSHTerminals(ctx context.Context, profile protocol.SshID, caller protocol.NodeID) ([]protocol.TerminalInfo, error)
	ReadTerminalSettings(ctx context.Context) (protocol.TerminalSettings, error)
	SaveTerminalSettings(ctx context.Context, settings protocol.TerminalSettings) (protocol.TerminalSettings, error)
	ReadSSHProfile(ctx context.Context, id protocol.SshID, revision uint64) (protocol.SshProfile, protocol.SshCredential, error)
}

// Host exposes narrowly scoped Node execution services to native modules.
type Host interface {
	ToolHost
	StorageHost
	TurnHost
	WakeHost
	RosterHost
	ConnectorHost
	RuntimeHost
}

// BuiltInSkill describes a compile-time skill bundled inside a native module.
type BuiltInSkill struct {
	Package string
	Skill   protocol.PluginSkill
	Tree    fs.FS
}

// SkillProvider is optionally implemented by native modules that ship built-in
// skills (for example, web-search:research).
type SkillProvider interface {
	Skills() []BuiltInSkill
}

// CommandPolicy describes a command or native service action at registration.
type CommandPolicy struct {
	ConfigurationWrite bool
}

// CommandPolicies is implemented by direct command handlers and optionally by
// services that declare the policy of their module-scoped actions.
type CommandPolicies interface {
	RegisteredCommands() map[string]CommandPolicy
}

// CommandHandler is optionally implemented by native modules that own direct
// Node protocol commands (such as native memory catalog CRUD).
type CommandHandler interface {
	CommandPolicies
	ExecuteCommand(ctx context.Context, host Host, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error)
}

// DispatchProvider is optionally implemented by native modules that own a
// persistent Node dispatch namespace (for example scheduled-tasks or reminders)
// so existing schedules and jobs continue running after legacy plugins retire.
type DispatchProvider interface {
	NativeDispatchNamespace() string
}

// ProfileMigrator upgrades a compiled module's existing local data in the
// startup write transaction, before recovery starts any turns.
type ProfileMigrator interface {
	MigrateProfile(context.Context, *sql.Conn) error
}

// SchemaExtension is an optional interface implemented by native Node modules
// that contribute SQLite tables or indexes to node.turso so product tables
// share single-database transactional atomicity with Harness without
// hardcoding product DDL in Harness's base schema.
type SchemaExtension interface {
	Module
	SchemaDDL() []string
}

// ModelContextProvider supplies transient data for the executing actor on each
// inference call, including turns where no tools are available. This data
// never becomes a conversation record.
type ModelContextProvider interface {
	ModelContextForTurn(context.Context, Host, *contract.AgentInvocation) ([]string, error)
}

// OCRProvider enables authorized page recognition on the module host.
// The implementation and model are still selected by the Node.
type OCRProvider interface {
	ProvidesOCR() bool
}

// DiscussionToolProvider identifies a native Node module whose tools should be
// mounted for workspace discussions.
type DiscussionToolProvider interface {
	ProvidesDiscussionTools() bool
}

// DirectoryDiscussionProvider declares the native association kinds whose
// private conversations use a role or team from the owner's directory.
type DirectoryDiscussionProvider interface {
	DirectoryDiscussions() []contract.DirectoryDiscussion
}

// ConversationHistoryProvider identifies a module's retired conversation kinds.
// Their transcripts remain available, but new turns cannot be admitted.
type ConversationHistoryProvider interface {
	ReadOnlyConversation(protocol.ConversationAssociation) bool
}

// Module is one compile-time native Node feature module.
type Module interface {
	ID() string
	ReplacesPlugins() []string
	Catalog() []ToolMeta
	ToolsForTurn(ctx context.Context, host Host, inv *contract.AgentInvocation) ([]toolapi.Tool, error)
}

// Assembly selects the compile-time Node modules and optional services.
type Assembly struct {
	index *index
	// SystemPrompt replaces the default product instructions for main and
	// delegated turns. An empty value selects the Harness default.
	SystemPrompt string
	// Nil and empty lists select no packages.
	BundledDefaults []plugins.DefaultPackage
	// BundledPackages is immutable and rooted at plugins/<name>, with plugins/catalog.json.
	BundledPackages fs.FS
	// DisableManagementRoutes excludes the shared hooks and remote host/runtime
	// administration commands from this product. Existing assemblies retain them.
	DisableManagementRoutes bool
	// The individual switches leave sibling management capabilities intact.
	// DisableManagementRoutes still disables every group for legacy hosts.
	DisableHooks                bool
	DisableConnectionManagement bool
	DisableRuntimeManagement    bool
	// DisableDeviceManagement removes system inspection, resource metrics
	// and process control independently of peer networking and automation.
	DisableDeviceManagement bool
	// ConfigureMarketSources lets downstream products customize, replace, or add
	// plugin, skill, and bot market sources before the Node serves requests.
	ConfigureMarketSources func(*MarketSourceRegistry)
	// ConfigureManagedModels lets downstream products register dynamic
	// account-backed model providers and runtime credential resolvers.
	ConfigureManagedModels func(ManagedModelHost)
	// ProviderTransport optionally wraps the transport for an installed
	// model package's authorization, named account requests and model calls.
	// Only inference has a turn ID. Check both package and digest before
	// granting access, then restrict signing to the intended HTTPS routes.
	// Returning nil keeps the original transport.
	ProviderTransport func(name, digest, turnID string, base http.RoundTripper) http.RoundTripper
	TurnBackends      []contract.TurnBackend
	Modules           []Module
}

// HasModule reports presence by identity, independently of service availability.
func (a Assembly) HasModule(id string) bool {
	for _, module := range a.Modules {
		if module.ID() == id {
			return true
		}
	}
	return false
}

// ReadOnlyConversation lets a module retain the history of a retired feature.
func (a Assembly) ReadOnlyConversation(association protocol.ConversationAssociation) bool {
	for _, m := range a.Modules {
		if history, ok := m.(ConversationHistoryProvider); ok && history.ReadOnlyConversation(association) {
			return true
		}
	}
	return false
}

// DirectoryDiscussions resolves the immutable product contributions at startup.
// Only one module may authorize a private association.
func (a Assembly) DirectoryDiscussions() (contract.DirectoryDiscussions, error) {
	rules := contract.DirectoryDiscussions{}
	for _, mod := range a.Modules {
		provider, ok := mod.(DirectoryDiscussionProvider)
		if !ok {
			continue
		}
		for _, rule := range provider.DirectoryDiscussions() {
			if !protocol.IsNativeDiscussionNamespace(rule.Namespace) || rule.Kind == "" || (rule.Directory != contract.DirectoryRole && rule.Directory != contract.DirectoryTeam) {
				return nil, fmt.Errorf("invalid directory discussion for module %q", mod.ID())
			}
			key := [2]string{rule.Namespace, rule.Kind}
			if _, duplicate := rules[key]; duplicate {
				return nil, fmt.Errorf("multiple modules declare directory discussion %q/%q", rule.Namespace, rule.Kind)
			}
			rules[key] = contract.DirectoryDiscussionRegistration{DirectoryDiscussion: rule, Module: mod.ID()}
		}
	}
	return rules, nil
}

// NativeSkillPackages returns the skill trees contributed by assembled modules.
func (a Assembly) NativeSkillPackages() []operations.NativeSkillPackage {
	if !plugins.SkillsEnabled {
		return nil
	}
	byPkg := map[string]*operations.NativeSkillPackage{}
	var order []string
	for _, m := range a.Modules {
		provider, ok := m.(SkillProvider)
		if !ok {
			continue
		}
		for _, item := range provider.Skills() {
			if item.Package == "" || item.Tree == nil {
				continue
			}
			pkg, exists := byPkg[item.Package]
			if !exists {
				pkg = &operations.NativeSkillPackage{Package: item.Package, Tree: item.Tree}
				byPkg[item.Package] = pkg
				order = append(order, item.Package)
			}
			pkg.Skills = append(pkg.Skills, item.Skill)
		}
	}
	out := make([]operations.NativeSkillPackage, 0, len(order))
	for _, name := range order {
		out = append(out, *byPkg[name])
	}
	return out
}

// SchemaDDL returns all SQLite DDL statements contributed by registered
// SchemaExtension modules.
func (a Assembly) SchemaDDL() []string {
	var ddl []string
	for _, mod := range a.Modules {
		if ext, ok := mod.(SchemaExtension); ok {
			ddl = append(ddl, ext.SchemaDDL()...)
		}
	}
	return ddl
}

// NativeSkills returns the protocol-facing metadata of all built-in module skills.
func (a Assembly) NativeSkills() []protocol.NativeSkill {
	if !plugins.SkillsEnabled {
		return nil
	}
	var out []protocol.NativeSkill
	for _, m := range a.Modules {
		provider, ok := m.(SkillProvider)
		if !ok {
			continue
		}
		for _, item := range provider.Skills() {
			out = append(out, protocol.NativeSkill{Package: item.Package, Skill: item.Skill})
		}
	}
	return out
}

// CommandHandlerFor returns the assembled module owning the given protocol
// command kind, if any.
func (a Assembly) CommandHandlerFor(kind string) CommandHandler {
	_, handler := a.CommandModuleFor(kind)
	return handler
}

// CommandModuleFor returns both the assembled Module and CommandHandler owning
// the given protocol command kind, if any.
func (a Assembly) CommandModuleFor(kind string) (Module, CommandHandler) {
	if a.index != nil {
		e := a.index.commands[kind]
		return e.owner, e.handler
	}
	for _, m := range a.Modules {
		if handler, ok := m.(CommandHandler); ok {
			if _, registered := handler.RegisteredCommands()[kind]; registered {
				return m, handler
			}
		}
	}
	return nil, nil
}

// ReplacesPlugin reports whether any assembled module supersedes the tool
// declarations of the named legacy plugin package.
func (a Assembly) ReplacesPlugin(name string) bool {
	for _, m := range a.Modules {
		if slices.Contains(m.ReplacesPlugins(), name) {
			return true
		}
	}
	return false
}

// LookupTool resolves presentation metadata for a canonical module tool name or
// its legacy plugin/MCP alias.
func (a Assembly) LookupTool(name string) (ToolMeta, bool) {
	if a.index != nil {
		meta, ok := a.index.tools[name]
		return meta, ok
	}
	for _, m := range a.Modules {
		for _, meta := range m.Catalog() {
			if meta.Name == name || (meta.LegacyPackage != "" && meta.LegacyAlias() == name) {
				return meta, true
			}
			if meta.LegacyServer != "" {
				legacyName := meta.LegacyName
				if legacyName == "" {
					legacyName = meta.Name
				}
				if toolapi.MCPToolName(meta.LegacyServer, legacyName) == name {
					return meta, true
				}
			}
		}
	}
	return ToolMeta{}, false
}

// BuildCustomTool constructs an toolapi.Tool directly from a ToolSpec and custom
// execution hooks (used by modules such as code-index workflows, OCR listing,
// and memory).
func BuildCustomTool(spec ToolSpec, instruction string, execute func(context.Context, canonical.ToolRequest) toolapi.ToolResult) (toolapi.Tool, error) {
	var schema map[string]any
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return toolapi.Tool{}, err
	}
	tool := toolapi.Tool{
		Definition:    toolapi.FunctionTool(spec.Name, spec.Description, schema),
		SchemaJSON:    spec.Parameters,
		ReadOnly:      spec.ReadOnly,
		Concurrent:    spec.Concurrent,
		StreamRead:    spec.StreamRead,
		Deferred:      !spec.Initial,
		Approval:      !spec.ReadOnly,
		LegacyPackage: spec.LegacyPackage,
		LegacyServer:  spec.LegacyServer,
		LegacyName:    spec.LegacyName,
		Instruction:   strings.TrimSpace(instruction),
		SearchLabels:  spec.SearchLabels(),
		Execute:       execute,
	}
	if spec.DiscussionAllowed {
		tool.Binding = &contract.ApprovalBinding{
			Tool:              spec.Name,
			DiscussionAllowed: true,
		}
	}
	return tool, nil
}

// ProjectTaskProposalReader exposes a native module's pending requests to its
// own views. A zero project selects every project visible to the caller.
type ProjectTaskProposalReader interface {
	ListProjectTaskProposals(context.Context, protocol.ProjectID) ([]protocol.ProjectTaskProposal, error)
}
