package moduleapi

import (
	"context"
	"encoding/json"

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

// TurnCompletionEvent carries the outcome and final assistant reply of an ended turn.
type TurnCompletionEvent struct {
	Session   protocol.SessionID
	Turn      protocol.TurnID
	Status    protocol.ConversationStatus
	ReplyText string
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
