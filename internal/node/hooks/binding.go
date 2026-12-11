package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	// BlockingExitCode is the conventional exit code (matching Claude Code
	// hooks) that returns hook stderr/stdout directly to the model as blocking
	// verification feedback so it can self-repair instead of failing the turn.
	BlockingExitCode   int32 = 2
	maxHookOutputBytes       = 2048
)

// Capture contains immutable admission data and callbacks into Node ownership.
// Claim and Finish must commit through the existing storage writer. Launch must
// run outside that transaction and retain its own native process ownership.
type Capture struct {
	Node     protocol.NodeID
	Project  protocol.ProjectID
	Worktree protocol.WorktreeID
	Session  protocol.SessionID
	Turn     protocol.TurnID
	Cwd      string
	Settings protocol.HooksSettings
	Admitted bool
	Stop     context.Context
	Claim    func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error
	Finish   func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error
	Launch   func(ctx context.Context, command string, timeoutMs uint64, environment map[string]string, stdin string) (protocol.ProcessCompletion, error)
}

type eventInput struct {
	Version  int                 `json:"schema_version"`
	Event    protocol.HooksPhase `json:"hook_event_name"`
	Node     string              `json:"node_id"`
	Project  string              `json:"project_id,omitempty"`
	Worktree string              `json:"worktree_id"`
	Session  string              `json:"session_id"`
	Turn     string              `json:"turn_id"`
	Cwd      string              `json:"cwd"`
	Tool     string              `json:"tool_name,omitempty"`
	ToolUse  string              `json:"tool_use_id,omitempty"`
	Status   string              `json:"status,omitempty"`
}

type Binding struct {
	captured       Capture
	before         atomic.Uint64
	after          atomic.Uint64
	turnEnd        atomic.Uint64
	mu             sync.Mutex
	turnEndSettled bool
	failure        error
}

// New freezes every script value so later settings updates affect new turns only.
func New(input Capture) *Binding {
	if !input.Admitted || !input.Settings.Enabled {
		return nil
	}
	settings := input.Settings
	clone := func(script *protocol.HooksScript) *protocol.HooksScript {
		if script == nil {
			return nil
		}
		value := *script
		if len(script.Tools) > 0 {
			value.Tools = append([]string(nil), script.Tools...)
		}
		return &value
	}
	settings.BeforeTool, settings.AfterTool, settings.TurnEnd = clone(settings.BeforeTool), clone(settings.AfterTool), clone(settings.TurnEnd)
	additional := make([]protocol.HooksEntry, len(settings.Additional))
	for i, entry := range settings.Additional {
		if len(entry.Script.Tools) > 0 {
			entry.Script.Tools = append([]string(nil), entry.Script.Tools...)
		}
		additional[i] = entry
	}
	settings.Additional = additional
	input.Settings = settings
	if input.Stop == nil {
		input.Stop = context.Background()
	}
	return &Binding{captured: input}
}

// WrapsTool reports whether any enabled before_tool or after_tool hook matches
// the named tool. Unmatched read-only tools retain full concurrency and stream
// pre-execution.
func (b *Binding) WrapsTool(tool string) bool {
	return b != nil && (len(ScriptsForTool(b.captured.Settings, protocol.HooksPhaseBeforeTool, tool)) > 0 || len(ScriptsForTool(b.captured.Settings, protocol.HooksPhaseAfterTool, tool)) > 0)
}
func (b *Binding) Before(ctx context.Context, tool, call string) error {
	if b == nil {
		return nil
	}
	_, _, err := b.executeWithResult(ctx, b.before.Add(1)-1, eventInput{Event: protocol.HooksPhaseBeforeTool, Tool: tool, ToolUse: call}, nil)
	return err
}
func (b *Binding) After(ctx context.Context, tool, call string, success bool) {
	_ = b.AfterWithFeedback(ctx, tool, call, success)
}

// AfterWithFeedback runs after_tool hooks. When a hook exits with
// BlockingExitCode (2), its captured output is returned for immediate model
// feedback without failing the turn. Other failures are remembered as usual.
func (b *Binding) AfterWithFeedback(ctx context.Context, tool, call string, success bool) string {
	if b == nil {
		return ""
	}
	status := "failed"
	if success {
		status = "succeeded"
	}
	outcome, output, err := b.executeWithResult(ctx, b.after.Add(1)-1, eventInput{Event: protocol.HooksPhaseAfterTool, Tool: tool, ToolUse: call, Status: status}, nil)
	if err != nil {
		if isExitCode(outcome, BlockingExitCode) && output != "" {
			return output
		}
		b.remember(err)
	}
	return ""
}

// HasTurnEnd reports whether any enabled turn_end hook is configured.
func (b *Binding) HasTurnEnd() bool {
	return b != nil && len(Scripts(b.captured.Settings, protocol.HooksPhaseTurnEnd)) > 0
}

// VerifyStop runs turn_end hooks as a pre-completion verification gate.
// Exit 0 settles turn_end so Complete will not re-run it.
// Exit 2 returns blocking feedback so the engine can let the model self-repair.
// Any other failure settles turn_end and fails the turn as usual.
func (b *Binding) VerifyStop(ctx context.Context) (string, error) {
	if !b.HasTurnEnd() {
		return "", nil
	}
	b.mu.Lock()
	alreadyFailed := b.failure != nil
	b.mu.Unlock()
	if alreadyFailed {
		return "", nil
	}
	ordinal := b.turnEnd.Add(1) - 1
	extraEnv := map[string]string{"SAILRY_HOOK_STOP_ATTEMPT": strconv.FormatUint(ordinal+1, 10)}
	outcome, output, err := b.executeWithResult(ctx, ordinal, eventInput{Event: protocol.HooksPhaseTurnEnd, Status: "completed"}, extraEnv)
	if err == nil {
		b.mu.Lock()
		b.turnEndSettled = true
		b.mu.Unlock()
		return "", nil
	}
	if isExitCode(outcome, BlockingExitCode) {
		if output == "" {
			output = "verification hook blocked completion (exit 2)"
		}
		return output, nil
	}
	b.mu.Lock()
	b.turnEndSettled = true
	b.mu.Unlock()
	b.remember(err)
	return "", err
}

func (b *Binding) Complete(ctx context.Context, status string) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	settled := b.turnEndSettled
	if b.failure != nil {
		status = "failed"
	}
	b.mu.Unlock()
	if settled && status == "completed" {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.failure
	}
	if _, _, err := b.executeWithResult(ctx, b.turnEnd.Add(1)-1, eventInput{Event: protocol.HooksPhaseTurnEnd, Status: status}, nil); err != nil {
		b.remember(err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.failure
}
func (b *Binding) remember(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failure == nil {
		b.failure = err
		return
	}
	code := protocol.ErrorCodeUnavailable
	var previous, current *protocol.Fault
	if errors.As(b.failure, &previous) {
		code = previous.Code
	}
	if errors.As(err, &current) && current.Code == protocol.ErrorCodeOutcomeUnknown {
		code = current.Code
	}
	message := hookMessage(b.failure)
	next := hookMessage(err)
	if len(message) < 4096 && !strings.Contains(message, next) {
		message += "; "
		chars := []rune(next)
		message += string(chars[:min(len(chars), max(4096-len(message), 0))])
	}
	// A reference must not hide a different failure that still needs reporting.
	var ref string
	if previous != nil && current != nil && previous.ReportOwned && current.ReportOwned && logging.ValidReportRef(previous.ReportRef) && logging.ValidReportRef(current.ReportRef) {
		ref = previous.ReportRef
		if current.Code == protocol.ErrorCodeOutcomeUnknown {
			ref = current.ReportRef
		}
	}
	b.failure = &protocol.Fault{Code: code, Message: message, ReportRef: ref, ReportOwned: ref != ""}
}
func hookMessage(err error) string {
	var fault *protocol.Fault
	if errors.As(err, &fault) {
		return fault.Message
	}
	return err.Error()
}
func (b *Binding) executeWithResult(ctx context.Context, ordinal uint64, input eventInput, extraEnv map[string]string) (finalOutcome protocol.ProcessOutcome, failOutput string, executionErr error) {
	phase := input.Event
	claimed := false
	// The hook boundary retains the source's uncertain outcome after unwinding.
	defer func() {
		panicked := recover() != nil
		if panicked {
			executionErr = &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "hook execution failed; side effects were not replayed"}
		}
		// After Tool and Turn End failures settle with the turn; Before Tool
		// failures only become tool results and do not necessarily fail the turn.
		if phase != protocol.HooksPhaseBeforeTool {
			return
		}
		var fault *protocol.Fault
		if !errors.As(executionErr, &fault) || fault == nil || fault.ReportOwned && logging.ValidReportRef(fault.ReportRef) {
			return
		}
		// An uncertain claim may be a refusal to replay a prior execution.
		if fault.Code == protocol.ErrorCodeInternal || fault.Code == protocol.ErrorCodeOutcomeUnknown && (claimed || panicked) {
			logging.Emit(slog.LevelError, slog.String("area", "hooks"), slog.String("operation", string(phase)),
				slog.String("phase", logging.Failed), slog.String("code", string(fault.Code)),
				slog.String("session", b.captured.Session.String()), slog.String("turn", b.captured.Turn.String()))
		}
	}()
	var scripts []Entry
	if phase == protocol.HooksPhaseBeforeTool || phase == protocol.HooksPhaseAfterTool {
		scripts = ScriptsForTool(b.captured.Settings, phase, input.Tool)
	} else {
		scripts = Scripts(b.captured.Settings, phase)
	}
	if len(scripts) == 0 || b.captured.Stop.Err() != nil {
		return protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}, "", nil
	}
	if b.captured.Claim == nil || b.captured.Finish == nil || b.captured.Launch == nil {
		return protocol.ProcessOutcome{}, "", &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "hook execution owner is unavailable"}
	}
	input.Version = 1
	input.Node, input.Worktree = b.captured.Node.String(), b.captured.Worktree.String()
	input.Session, input.Turn, input.Cwd = b.captured.Session.String(), b.captured.Turn.String(), b.captured.Cwd
	if b.captured.Project != (protocol.ProjectID{}) {
		input.Project = b.captured.Project.String()
	}
	body, err := json.Marshal(input)
	if err != nil {
		return protocol.ProcessOutcome{}, "", err
	}
	stdin := string(body) + "\n"
	if err := b.captured.Claim(ctx, b.captured.Turn, phase, ordinal); err != nil {
		return protocol.ProcessOutcome{}, "", err
	}
	claimed = true
	metadata := map[string]string{
		"SAILRY_HOOK_EVENT": string(phase), "SAILRY_HOOK_NODE": input.Node,
		"SAILRY_HOOK_WORKTREE": input.Worktree, "SAILRY_HOOK_SESSION": input.Session, "SAILRY_HOOK_TURN": input.Turn,
	}
	if input.Tool != "" {
		metadata["SAILRY_HOOK_TOOL"] = input.Tool
	}
	if input.Status != "" {
		metadata["SAILRY_HOOK_STATUS"] = input.Status
	}
	for k, v := range extraEnv {
		metadata[k] = v
	}
	outcome := protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}
	var result error
	for _, entry := range scripts {
		if ctx.Err() != nil || b.captured.Stop.Err() != nil {
			if success(outcome, result) {
				outcome = protocol.ProcessOutcome{Kind: "cancelled"}
			}
			break
		}
		completion, err := b.captured.Launch(ctx, entry.Script.Command, entry.Script.TimeoutMs, metadata, stdin)
		if !success(completion.Outcome, err) {
			uncertain := isUnknown(err) || completion.Outcome.Kind == "unknown"
			if success(outcome, result) || uncertain {
				outcome, result = completion.Outcome, err
				if out := captureHookOutput(completion); out != "" {
					failOutput = out
				}
			}
			if phase == protocol.HooksPhaseBeforeTool || uncertain || isExitCode(completion.Outcome, BlockingExitCode) {
				break
			}
		}
	}
	finalOutcome = outcome
	// Completion recording is not cancelled with the effect; an interrupted script
	// must leave a terminal receipt instead of looking safe to execute again.
	if err := b.captured.Finish(context.WithoutCancel(ctx), b.captured.Turn, phase, ordinal, outcome, result); err != nil {
		return finalOutcome, failOutput, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "hook completion could not be recorded: " + err.Error() + "; script was not replayed"}
	}
	if result != nil {
		return finalOutcome, failOutput, result
	}
	if success(outcome, nil) {
		return finalOutcome, "", nil
	}
	code := protocol.ErrorCodeUnavailable
	if phase == protocol.HooksPhaseBeforeTool {
		code = protocol.ErrorCodePermissionDenied
	}
	if outcome.Kind == "unknown" {
		return finalOutcome, failOutput, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: string(phase) + " hook outcome is uncertain" + outcomeDetail(outcome) + "; script was not replayed"}
	}
	msg := string(phase) + " hook failed: " + outcome.Kind + outcomeDetail(outcome)
	if outcome.Kind == "exited" && failOutput != "" {
		msg += "\n" + failOutput
	}
	return finalOutcome, failOutput, &protocol.Fault{Code: code, Message: msg}
}

func isExitCode(outcome protocol.ProcessOutcome, want int32) bool {
	if outcome.Kind != "exited" {
		return false
	}
	switch code := outcome.Data.(type) {
	case int32:
		return code == want
	case *int32:
		return code != nil && *code == want
	case int:
		return int32(code) == want
	}
	return false
}

func captureHookOutput(completion protocol.ProcessCompletion) string {
	text := strings.TrimSpace(completion.Stderr.Text)
	if text == "" {
		text = strings.TrimSpace(completion.Stdout.Text)
	}
	if len(text) <= maxHookOutputBytes {
		return text
	}
	cut := maxHookOutputBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
func success(outcome protocol.ProcessOutcome, err error) bool {
	if err != nil || outcome.Kind != "exited" {
		return false
	}
	switch code := outcome.Data.(type) {
	case int32:
		return code == 0
	case *int32:
		return code != nil && *code == 0
	case int:
		return code == 0
	}
	return false
}
func isUnknown(err error) bool {
	var value *protocol.Fault
	return errors.As(err, &value) && value.Code == protocol.ErrorCodeOutcomeUnknown
}
func outcomeDetail(outcome protocol.ProcessOutcome) string {
	switch value := outcome.Data.(type) {
	case int32:
		return " " + strconv.FormatInt(int64(value), 10)
	case *int32:
		if value != nil {
			return " " + strconv.FormatInt(int64(*value), 10)
		}
	case string:
		return ": " + value
	case *string:
		if value != nil {
			return ": " + *value
		}
	}
	return ""
}
