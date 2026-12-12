package engine

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/telemetry"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type observedTurnPanic struct{ error }

func (e *observedTurnPanic) Unwrap() error { return e.error }

var knownBuiltinTools = map[string]bool{
	"set_session_title":        true,
	"ask_user":                 true,
	"read_session":             true,
	"read_sessions":            true,
	"read_tool_output":         true,
	"manage_context":           true,
	"run_tool_pipeline":        true,
	"tool_search":              true,
	"call_tool":                true,
	"spawn_agent":              true,
	"wait_agent":               true,
	clockTimeTool:              true,
	clockSleepTool:             true,
	"guide_agent":              true,
	"list_subagents":           true,
	"stop_agent":               true,
	"update_plan":              true,
	"load_skill":               true,
	"read_skill_resource":      true,
	"load_role_skill":          true,
	"read_role_skill_resource": true,
}

// diagnosticToolToken returns a privacy-safe tool identifier for error reports:
// "mcp", "third_party", "builtin.<name>", "official.<pack>.<tool>", or "".
func diagnosticToolToken(tool *Tool) string {
	if tool == nil {
		return ""
	}
	if tool.MCPAuthority != (mcp.AuthorityKey{}) || strings.HasPrefix(tool.Definition.Name, "mcp_") {
		return "mcp"
	}
	if tool.Binding != nil && tool.Binding.Owner.Name != "" {
		if pack, exposed, official := operations.Official(tool.Binding.Owner, tool.Definition.Name); official {
			if named, valid := telemetry.OfficialTool(pack, exposed); valid {
				return "official." + named.Name
			}
		}
		return "third_party"
	}
	if tool.Binding != nil && tool.Binding.Operation != nil && *tool.Binding.Operation != "" {
		return "builtin." + string(*tool.Binding.Operation)
	}
	if knownBuiltinTools[tool.Definition.Name] {
		return "builtin." + tool.Definition.Name
	}
	return ""
}

type turnStageError struct {
	stage string
	tool  string
	err   error
}

func (e *turnStageError) Error() string { return e.err.Error() }
func (e *turnStageError) Unwrap() error { return e.err }

// wrapTurnStage annotates an error with the turn stage, optional classified
// tool token, and origin stacktrace while preserving the deepest stage if
// already wrapped.
func wrapTurnStage(stage, tool string, err error) error {
	if err == nil || errors.Is(err, errQueuedSteer) || errors.Is(err, errChildHandedOff) {
		return err
	}
	if _, already := errors.AsType[*turnStageError](err); already {
		return err
	}
	return &turnStageError{stage: stage, tool: tool, err: logging.WrapStack(err)}
}

// The receipt only admits a turn. Its execution owns the settled failure unless
// the same cause was already observed at the model request or panic boundary.
func recordTurnFailure(run protocol.ConversationRun, cause error) {
	if run.Status != protocol.ConversationStatusFailed || run.Error == nil || errors.Is(cause, context.Canceled) {
		return
	}
	if _, observed := errors.AsType[*observedTurnPanic](cause); observed {
		return
	}
	if doom, ok := errors.AsType[*doomLoopAbortError](cause); ok {
		attrs := []slog.Attr{
			slog.String("area", "agent"),
			slog.String("operation", "turn"),
			slog.String("phase", logging.Failed),
			slog.String("code", string(protocol.ErrorCodeUnavailable)),
			slog.String("reason_code", "tool_doom_loop"),
			slog.String("stage", "tools"),
		}
		if doom.tool != "" {
			attrs = append(attrs, slog.String("tool", doom.tool))
		}
		logging.Emit(slog.LevelWarn, attrs...)
		return
	}
	if f, ok := errors.AsType[*model.Failure](cause); ok && (f.RequestObserved() || f.Kind == model.Cancelled) {
		return
	}
	fault := run.Error
	if fault.Code == protocol.ErrorCodeCancelled || fault.Code == protocol.ErrorCodePermissionDenied || fault.ConfigurationReason().Expected() || fault.ReportOwned && logging.ValidReportRef(fault.ReportRef) {
		return
	}
	code := protocol.ErrorCodeInternal
	if typed, ok := errors.AsType[*protocol.Fault](cause); ok {
		code = typed.Code
	} else if _, ok := errors.AsType[*model.Failure](cause); ok {
		code = fault.Code
	}
	ref := fault.ReportRef
	if !logging.ValidReportRef(ref) {
		ref = uuid.NewString()
	}
	attrs := []slog.Attr{
		slog.String("area", "agent"),
		slog.String("operation", "turn"),
		slog.String("phase", logging.Failed),
		slog.String("code", string(code)),
		slog.String("configuration_reason", string(fault.ConfigurationReason())),
		slog.String("report_ref", ref),
	}
	if run.Session != (protocol.SessionID{}) {
		attrs = append(attrs, slog.String("session", run.Session.String()))
	}
	if run.Turn != (protocol.TurnID{}) {
		attrs = append(attrs, slog.String("turn", run.Turn.String()))
	}
	detail := fault.Message
	if detail == "" && cause != nil {
		detail = cause.Error()
	}
	if detail != "" {
		attrs = append(attrs, slog.String("detail", detail))
	}
	if staged, ok := errors.AsType[*turnStageError](cause); ok {
		if staged.stage != "" {
			attrs = append(attrs, slog.String("stage", staged.stage))
		}
		if staged.tool != "" {
			attrs = append(attrs, slog.String("tool", staged.tool))
		}
	}
	if stackAttr := logging.StackAttr(cause); stackAttr.Key != "" {
		attrs = append(attrs, stackAttr)
	}
	logging.Emit(slog.LevelError, attrs...)
}

// Anonymous usage counters: results, modes, tool and model names from the
// reviewed lists, error codes, durations and token counts. Never content.

// observeTurn counts a finished task turn once, after its run committed.
func (r *Runtime) observeTurn(run protocol.ConversationRun, mode protocol.WorkMode, subagent bool) {
	if run.Kind != protocol.ConversationRunKindTask {
		return
	}
	var result string
	switch run.Status {
	case protocol.ConversationStatusCompleted, protocol.ConversationStatusContinued:
		result = "completed"
	case protocol.ConversationStatusFailed, protocol.ConversationStatusInterrupted:
		result = "failed"
	case protocol.ConversationStatusCancelled:
		result = "cancelled"
	default:
		return
	}
	var code *protocol.ErrorCode
	if run.Error != nil {
		code = &run.Error.Code
	} else if result == "cancelled" {
		cancelled := protocol.ErrorCodeCancelled
		code = &cancelled
	}
	r.telemetry.Observe(telemetry.Turn(result, mode, subagent, code))
}

// CountedTool is how a call of one of a turn's registered tools is counted.
// A name the turn did not register is not counted. A tool without a package
// binding was registered by the Node itself and is a built-in under its
// registered name, unless telemetry.UncountedBuiltins leaves it out. A
// package's tool is named only when its owner is a package the application
// ships (operations.Official); a connected server's tool and any other
// package's tool are counted without a name.
func CountedTool(tools []Tool, name string) (telemetry.Tool, bool) {
	tool := findTool(tools, name)
	switch {
	case tool == nil:
		return telemetry.Tool{}, false
	case tool.Binding == nil || tool.Binding.Owner.Name == "":
		return telemetry.BuiltinTool(tool.Definition.Name)
	case strings.HasPrefix(name, "mcp_"):
		return telemetry.MCPTool(), true
	}
	if pack, exposed, official := operations.Official(tool.Binding.Owner, name); official {
		if named, valid := telemetry.OfficialTool(pack, exposed); valid {
			return named, true
		}
	}
	return telemetry.ThirdPartyTool(), true
}

// observeTool counts a tool call under the consent it started with.
func observeTool(metric *telemetry.Capture, ctx context.Context, tools []Tool, name string, result ToolResult, started time.Time) {
	tool, counted := CountedTool(tools, name)
	if metric == nil || !counted {
		return
	}
	outcome, code := "success", (*protocol.ErrorCode)(nil)
	switch {
	case ctx.Err() != nil:
		cancelled := protocol.ErrorCodeCancelled
		outcome, code = "cancelled", &cancelled
	case result.Failure != nil && result.Failure.Code == protocol.ErrorCodePermissionDenied:
		outcome, code = "denied", &result.Failure.Code
	case result.Failure != nil:
		outcome, code = "error", &result.Failure.Code
	case result.Error || result.ReturnedError:
		outcome = "error"
	}
	metric.Record(telemetry.ToolCall(tool, outcome, code, time.Since(started)))
}

// observeModel counts one model request.
func (r *Runtime) observeModel(metric *telemetry.Capture, binding model.Binding, attempt model.Attempt) {
	if metric == nil {
		return
	}
	outcome, code := "success", (*protocol.ErrorCode)(nil)
	if failure := attempt.Failure; failure != nil {
		outcome = "error"
		fault := model.Fault(failure).Code
		if failure.Kind == "cancelled" {
			outcome, fault = "cancelled", protocol.ErrorCodeCancelled
		}
		code = &fault
	}
	count := func(value *uint64) uint64 {
		if value == nil {
			return 0
		}
		return *value
	}
	usage := attempt.Usage
	tokens := telemetry.Tokens{Input: count(usage.Input), Output: count(usage.Output), CacheRead: count(usage.CacheRead), CacheWrite: count(usage.CacheWrite)}
	metric.Record(telemetry.ModelRequest(r.telemetry.Model(binding.Provider, binding.Config.Model), outcome, attempt.Status, code, nil, tokens))
}
