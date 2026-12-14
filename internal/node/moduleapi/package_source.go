package moduleapi

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// PackageSourceProvider is the product's external work source service.
// The Node authenticates the package and derives its project from the captured
// callback. The provider checks the user's source binding for every exchange.
type PackageSourceProvider interface {
	CallPackageSource(ctx context.Context, host Host, packageID string, project protocol.ProjectID, operation string, input json.RawMessage) (json.RawMessage, error)
}

// WorkSourcePlugin describes an enabled compatible plugin declaring work.sources
// (and optional declarative work_source / websocket metadata).
type WorkSourcePlugin struct {
	Package           string                                `json:"package"`
	Declaration       *protocol.PluginWorkSourceDeclaration `json:"declaration,omitempty"`
	HasWebSocket      bool                                  `json:"has_websocket,omitempty"`
	AllowOwnerCommand bool                                  `json:"allow_owner_command,omitempty"`
}

// PluginWebSocketSpec configures one desired Node-managed WebSocket connection
// for an installed plugin declaring network.websocket.
type PluginWebSocketSpec struct {
	Package       string          `json:"package"`
	ConnectionKey string          `json:"connection_key"`
	Input         json.RawMessage `json:"input,omitempty"`
}

// PluginWebSocketStatus reports the live status of a managed plugin WebSocket.
type PluginWebSocketStatus struct {
	Package       string `json:"package"`
	ConnectionKey string `json:"connection_key"`
	Connected     bool   `json:"connected"`
	LastError     string `json:"last_error,omitempty"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// WorkSourcePluginHost is an optional Host capability exposing declarative
// work_source plugins, Node-managed WebSocket reconciliation, and delivery wakes.
type WorkSourcePluginHost interface {
	EnabledWorkSourcePlugins(ctx context.Context) ([]WorkSourcePlugin, error)
	ReconcilePluginWebSockets(ctx context.Context, specs []PluginWebSocketSpec) error
	PluginWebSocketStatuses() []PluginWebSocketStatus
	NotifyPluginWorkSourceDelivery(ctx context.Context, pkg, sourceID string) error
	Events() *EventBus
}

// ProjectTaskWorkPublisher lets a module invalidate the work projection after
// an out-of-band change, such as a message received from a channel.
type ProjectTaskWorkPublisher interface {
	NotifyProjectTaskWorkChanged(context.Context) error
}

// ProjectTaskFollowUpHost lets a native module submit a controller message
// for a routed task's delivery revision. Repeating the exact message returns
// the original execution turn.
type ProjectTaskFollowUpHost interface {
	SubmitProjectTaskFollowUp(ctx context.Context, task protocol.RequestID, revision uint64, text string) (protocol.TurnID, error)
}

// ProjectTaskStopHost queues a durable stop for a desktop-owned execution receipt.
type ProjectTaskStopHost interface {
	QueueProjectTaskStop(context.Context, protocol.RequestID, protocol.SessionID) error
}

// TurnCompletionEvent carries the outcome and final assistant reply of an ended turn.
type TurnCompletionEvent struct {
	// Origin is captured from the admitted run, never from message text.
	OriginModule string `json:"-"`
	OriginLabel  string `json:"-"`
	Session      protocol.SessionID
	Turn         protocol.TurnID
	Status       protocol.ConversationStatus
	ReplyText    string
	Error        string
}

// SessionTranscriptEntry is a bounded, read-only excerpt of one visible
// conversation entry (author text and tool call summaries).
type SessionTranscriptEntry struct {
	Sequence uint64   `json:"sequence"`
	Author   string   `json:"author"`
	Text     string   `json:"text,omitempty"`
	Tools    []string `json:"tools,omitempty"`
}

// SessionTranscriptHost is an optional Host capability allowing trusted native
// modules to read bounded recent visible entries from an authorized session.
type SessionTranscriptHost interface {
	ReadSessionTranscript(ctx context.Context, session protocol.SessionID, limit int) ([]SessionTranscriptEntry, error)
}

// SessionArtifactHost is an optional Host capability allowing trusted native
// modules to list published HTML artifacts owned by an authorized session.
type SessionArtifactHost interface {
	ListSessionArtifacts(ctx context.Context, session protocol.SessionID) ([]protocol.ArtifactSummary, error)
}

// ProjectTaskTranscriptHost reads visible entries from the execution session
// bound to a desktop-owned routed task under the current executor grant.
type ProjectTaskTranscriptHost interface {
	ReadProjectTaskTranscript(ctx context.Context, task protocol.RequestID, session protocol.SessionID, limit int) ([]SessionTranscriptEntry, error)
}

// TurnCompletionObserver is an optional module interface notified after a turn ends.
type TurnCompletionObserver interface {
	OnTurnCompleted(ctx context.Context, host Host, event TurnCompletionEvent)
}

// PendingSessionApproval describes one pending tool approval waiting in a session.
type PendingSessionApproval struct {
	Approval  protocol.ConversationApproval
	Tool      string
	Arguments json.RawMessage
}

// SessionApprovalHost is an optional Host capability allowing trusted native
// modules to list and resolve one-time pending approvals for authorized owner
// sessions outside active agent turns (for example, from an authenticated IM
// owner reply).
type SessionApprovalHost interface {
	ListPendingSessionApprovals(ctx context.Context, session protocol.SessionID) ([]PendingSessionApproval, error)
	ResolveSessionApproval(ctx context.Context, session protocol.SessionID, approval protocol.ApprovalID, decision protocol.ConversationDecision) (protocol.ConversationApproval, error)
}

// ApprovalPendingEvent carries a newly pending tool approval waiting on user
// confirmation in a session.
type ApprovalPendingEvent struct {
	Session   protocol.SessionID
	Turn      protocol.TurnID
	Approval  protocol.ConversationApproval
	Tool      string
	Arguments json.RawMessage
}

// ApprovalPendingObserver is an optional module interface notified when a tool
// call pauses waiting for interactive user approval.
type ApprovalPendingObserver interface {
	OnApprovalPending(ctx context.Context, host Host, event ApprovalPendingEvent)
}

// ConversationModeInfo describes an enabled host-scope plugin conversation mode.
type ConversationModeInfo struct {
	Key         string
	Label       string
	Description string
	ReadOnly    bool
}

// ConversationModeHost is an optional Host capability exposing enabled plugin
// conversation modes so coordinators can choose among built-in and plugin modes.
type ConversationModeHost interface {
	ListConversationModes(ctx context.Context) ([]ConversationModeInfo, error)
}

// WorkspaceCommandHost is an optional Host capability allowing trusted local
// native modules (such as Assistant) to inspect, merge, and clean up project
// worktrees through the Node's sanctioned workspace command pipeline.
type WorkspaceCommandHost interface {
	MainWorktreeID(ctx context.Context, project protocol.ProjectID) (protocol.WorktreeID, error)
	RunLocalWorkspaceCommand(ctx context.Context, command protocol.Command) (protocol.Output, error)
}

// WorkspaceRequestHost lets a local controller persist a durable workspace
// request and inspect its original admission on the owning Node after a disconnect.
type WorkspaceRequestHost interface {
	RunWorkspaceRequest(context.Context, protocol.Request) (protocol.Output, error)
	InspectWorkspaceRequest(context.Context, protocol.Request) (protocol.RequestOutcome, error)
}

// SessionContextStats summarizes a session's context usage and run state.
type SessionContextStats = contract.SessionContextStats

// SessionBotSwitch describes an in-place Bot switch on an idle session.
type SessionBotSwitch = contract.SessionBotSwitch

// SessionHandoffHost is an optional Host capability allowing trusted local
// native modules to inspect session context footprint and switch an idle
// session's Bot role (and optionally worktree) in-place.
type SessionHandoffHost interface {
	ReadSessionContextStats(ctx context.Context, session protocol.SessionID) (SessionContextStats, error)
	ReadRoleContextWindow(ctx context.Context, role protocol.RoleReference) (uint32, error)
	SwitchModuleSessionBot(ctx context.Context, req SessionBotSwitch) (protocol.Session, error)
}

// ProjectTaskSessionHandoffHost extends SessionHandoffHost with team-aware
// context-window resolution and fresh-session project_task_work rebinding.
type ProjectTaskSessionHandoffHost interface {
	ReadRoleContextWindowInTeam(ctx context.Context, role protocol.RoleReference, team *protocol.TeamID) (uint32, error)
	RebindProjectTaskWorkSession(ctx context.Context, previousSession, nextSession protocol.SessionID, role *protocol.RoleReference, worktree protocol.WorktreeID) error
}
