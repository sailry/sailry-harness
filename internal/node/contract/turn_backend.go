package contract

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ErrSteerUnsupported signals that an external turn backend cannot inject
// live guidance into an in-flight turn, so the engine should interrupt and
// replay the guidance on a follow-up turn.
var ErrSteerUnsupported = errors.New("turn backend does not support live steering")

// TurnContext exposes the narrow, secret-free routing metadata of one turn.
type TurnContext struct {
	SessionID       protocol.SessionID
	TurnID          protocol.TurnID
	ProjectID       protocol.ProjectID
	WorktreePath    string
	RoleID          protocol.RoleID
	ProviderID      protocol.ProviderID
	ProviderName    string
	ProviderPreset  string
	ProviderPackage string
	Model           string
	Mode            protocol.WorkMode
	Permission      protocol.Permission
	TurnOrigin      *protocol.TurnOrigin
}

// TurnBackend executes a full conversation turn outside the built-in model
// loop while Sailry retains durable history, queuing, approvals, and feeds.
type TurnBackend interface {
	ID() string
	// Match decides quickly (without blocking network I/O) whether this
	// backend owns the turn. Returning false falls back to the built-in loop.
	Match(ctx context.Context, tc TurnContext) bool
	// Execute runs one blocking turn, forwarding incremental output and tool
	// activity through sink until completion or context cancellation.
	Execute(ctx context.Context, req ExternalTurnRequest, sink TurnSink) error
	// Steer optionally injects live guidance into a running turn.
	Steer(ctx context.Context, session protocol.SessionID, turn protocol.TurnID, text string) error
}

// ExternalTurnRequest captures the immutable context of one external turn.
type ExternalTurnRequest struct {
	Context        TurnContext
	Prompt         string
	Attachments    []protocol.AttachmentID
	ReadAttachment func(ctx context.Context, id protocol.AttachmentID) (protocol.Attachment, []byte, error)
	SystemPrompt   string
	SystemNotes    []string
}

// TurnSink receives ordered output, tool lifecycle updates, usage metrics,
// and permission requests from an external TurnBackend. Interactive questions
// are intentionally outside this minimal SPI and should be offered through
// host tools or MCP servers.
type TurnSink interface {
	TextDelta(text string) error
	ReasoningDelta(text string) error
	ToolStarted(call ExternalToolCall) error
	ToolUpdated(call ExternalToolCall) error
	ToolFinished(res ExternalToolResult) error
	RequestPermission(ctx context.Context, req ExternalPermissionRequest) (ExternalPermissionDecision, error)
	Usage(u ExternalUsage)
}

// ExternalToolCall describes a tool invocation initiated by an external agent.
type ExternalToolCall struct {
	CallID    string
	Name      string
	Title     string
	Kind      string
	Arguments json.RawMessage
}

// ExternalToolResult reports the terminal outcome of an external tool call.
type ExternalToolResult struct {
	CallID  string
	Status  string
	Output  string
	IsError bool
}

// ExternalPermissionRequest asks the host to authorize an external tool call.
type ExternalPermissionRequest struct {
	CallID    string
	ToolName  string
	Title     string
	Kind      string
	Arguments json.RawMessage
	Options   []ExternalPermissionOption
}

// ExternalPermissionOption mirrors one selectable permission outcome.
type ExternalPermissionOption struct {
	ID    string
	Label string
	Kind  string
}

// ExternalPermissionDecision returns the selected option ID or cancellation.
type ExternalPermissionDecision struct {
	OptionID  string
	Cancelled bool
}

// ExternalUsage records token usage reported by an external runtime turn.
type ExternalUsage struct {
	InputTokens     int64
	OutputTokens    int64
	ReasoningTokens int64
	CacheReadTokens int64
}
