// Package toolapi defines the declarations and results shared between the
// native module API and the agent engine, without loading an execution loop.
package toolapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Tool is one captured declaration and executor. Concurrency and authority are
// properties of the captured registration, never arguments supplied by a model.
type Tool struct {
	// TraceModule is the registration owner, independent of legacy aliases.
	TraceModule string
	Definition  fantasy.FunctionTool
	SchemaJSON  json.RawMessage
	ReadOnly    bool
	Concurrent  bool
	// Sequence opts a serial tool into ordered, fail-stop admission within
	// one model reply. Only observations may follow the initial action.
	Sequence *ToolSequence
	// StreamRead permits a native read to start before its model response is committed.
	StreamRead bool
	// FilePaths identifies the exact files a native file tool reads or changes.
	FilePaths  func(canonical.ToolRequest) []string
	Deferred   bool
	Delegation bool
	Approval   bool
	// Confirm reports whether one prepared call of a tool without Approval
	// asks first: a read-only tool with an optional project write.
	Confirm func(canonical.ToolRequest) bool
	Binding *contract.ApprovalBinding
	Execute func(context.Context, canonical.ToolRequest) ToolResult
	Prepare func(context.Context, canonical.ToolRequest) error
	// ReleasePrepared drops transient preparation even when the call never
	// reaches Execute. It is safe to call after Execute has consumed it.
	ReleasePrepared   func(canonical.ToolRequest)
	ObserveHistory    func([]canonical.Record)
	ConfigureApproval func(context.Context, *sql.Conn, canonical.ToolRequest, protocol.ConversationApproval) (protocol.ConversationApproval, error)
	Approved          func(canonical.ToolRequest, protocol.ApprovalID, protocol.RequestID)
	Close             func() error
	Instruction       string
	TurnInstruction   prompt.Part
	// PrivateArguments keeps the model input in the current execution only.
	PrivateArguments bool
	ContextParts     []string
	BeforeModel      func(context.Context, []canonical.Record, ToolResultReader) (bool, error)
	BindDelegation   func(Tool) Tool
	// Guidance makes BindDelegation receive guide_agent instead of spawn_agent.
	Guidance bool
	// Flow lists the operations a package flow may run.
	Flow []protocol.ToolOperation
	// Exposed is the name an MCP tool is offered under when no other tool
	// owns it. A package tool is offered under its declared name.
	Exposed      string
	MCPAuthority mcp.AuthorityKey
	// Display is how the turn's records show a call of a tool that no package
	// declaration describes, such as one an MCP server lists.
	Display *protocol.ToolDisplay
	// SearchLabels are the captured display labels and translations used only
	// for discovery. They do not enlarge the model's tool declarations.
	SearchLabels []string
	// LegacyPackage, LegacyServer and LegacyName identify a former bundled
	// plugin tool (or plugin MCP tool when LegacyServer is non-empty) that this
	// native module tool supersedes. History, tool_search, skills and assistant
	// selectors referencing the legacy alias resolve to this tool.
	LegacyPackage string
	LegacyServer  string
	LegacyName    string
	schemas       Schemas
	// ExecutePrepared runs a call with arguments a package prepared. The call
	// keeps the identity the model sent; the arguments are what executes.
	ExecutePrepared func(context.Context, canonical.ToolRequest, json.RawMessage) ToolResult
}

type ToolSequence struct {
	Limit       int
	Observation bool
}

// FunctionTool constructs a fantasy.FunctionTool for callers outside engine
// without importing the model SDK directly.
func FunctionTool(name, description string, inputSchema map[string]any) fantasy.FunctionTool {
	return fantasy.FunctionTool{Name: name, Description: description, InputSchema: inputSchema}
}

// LegacyAlias returns the former plugin-scoped (or MCP-scoped) canonical alias
// superseded by this tool, or an empty string if none applies.
func (t Tool) LegacyAlias() string {
	if !Native(t) || t.LegacyPackage == "" {
		return ""
	}
	name := t.LegacyName
	if name == "" {
		name = t.Definition.Name
	}
	if t.LegacyServer != "" {
		return mcp.Alias(t.LegacyPackage, t.LegacyServer, name)
	}
	return operations.Alias(t.LegacyPackage, name)
}

// ToolResultReader materializes a selected result for a package hook. The
// canonical history passed to the hook retains its stored asset references.
type ToolResultReader func(*canonical.ToolResponse) (json.RawMessage, error)

type ToolResult struct {
	// HistoryValue replaces Value in canonical history when provided. The
	// executing model still sees Value, including in later steps of this turn.
	HistoryValue    any
	Collect         *collectedChild
	Meta            *map[string]json.RawMessage
	ReturnedFailure *protocol.ToolFailure
	ReturnedError   bool
	Value           any
	Format          canonical.ToolFormat
	Error           bool
	Failure         *protocol.Fault
	Context         *canonical.Context
	// Attachments are stored assets shown with the result and never sent to
	// the model.
	Attachments  []canonical.Attachment
	modelFailure string
}

// WithModelFailure retains the classification of a direct model request for
// tool diagnostics, without changing the tool response kept in history.
func (result ToolResult) WithModelFailure(failure interface{ ToolFailureKind() (string, bool) }) ToolResult {
	if failure != nil {
		if kind, ok := failure.ToolFailureKind(); ok {
			result.modelFailure = kind
		}
	}
	return result
}

// Schemas are kept private on Tool. Only the engine installs the validated
// declaration and its inherited delegation restrictions.
type Schemas struct {
	Local  *jsonschema.Schema
	Parent *jsonschema.Schema
}

func Compiled(t *Tool) *Schemas              { return &t.schemas }
func ModelFailure(result *ToolResult) string { return result.modelFailure }

func Native(tool Tool) bool { return tool.Binding == nil || tool.Binding.Owner.Name == "" }

type collectedChild struct {
	session protocol.SessionID
	turn    protocol.TurnID
}

// CollectChild marks the child result consumed by an engine-owned tool.
func CollectChild(session protocol.SessionID, turn protocol.TurnID) *collectedChild {
	return &collectedChild{session: session, turn: turn}
}

func ChildIDs(c *collectedChild) (protocol.SessionID, protocol.TurnID) { return c.session, c.turn }

// MCPToolName is the name an MCP tool is offered under when it is unique.
func MCPToolName(server, tool string) string {
	return "mcp__" + ToolLabel(server) + "__" + ToolLabel(tool)
}

func ToolLabel(label string) string {
	return strings.Map(func(character rune) rune {
		if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || character == '_' || character == '-' {
			return character
		}
		return '_'
	}, label)
}
