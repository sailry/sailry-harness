package engine

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func formatCompactTokens(n uint64) string {
	if n >= 1000 {
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return strconv.FormatUint(n, 10)
}

// runtimeMeter renders a compact ephemeral resource line for tool-loop steps so
// the model can pace exploration and manage context without mutating cached
// prefixes or persisting stale meter history.
func runtimeMeter(x *execution, binding model.Binding, state store.AgentState, now time.Time) string {
	// x.modelSteps is 1-based inside infer (incremented in turn.go before infer).
	if x == nil || x.modelSteps <= 1 || x.sessionRoute {
		return ""
	}
	used := contextTokens(state.Records)
	limit := uint64(capturedModel(binding).Context)
	if limit == 0 {
		limit = uint64(x.contextLimit)
	}
	var pct uint64
	if limit > 0 {
		pct = min(uint64(100), used*100/limit)
	}
	if x.modelSteps < 3 && !(limit > 0 && pct >= 50) && x.exploreStreak < 2 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<runtime-meter>ctx: ")
	b.WriteString(formatCompactTokens(used))
	if limit > 0 {
		b.WriteByte('/')
		b.WriteString(formatCompactTokens(limit))
		fmt.Fprintf(&b, " (%d%%)", pct)
	}
	fmt.Fprintf(&b, " | step: %d", x.modelSteps)
	if !x.startedAt.IsZero() && now.After(x.startedAt) {
		fmt.Fprintf(&b, " | elapsed: %ds", int(now.Sub(x.startedAt).Seconds()))
	}
	if x.persistence.localClock() {
		fmt.Fprintf(&b, " | remaining: %ds", max(0, int64(x.persistence.deadline.Sub(now)/time.Second)))
	}
	if x.exploreStreak >= 2 {
		fmt.Fprintf(&b, " | read_streak: %d", x.exploreStreak)
	}
	if limit > 0 && pct >= 50 && findTool(x.tools, manageContextToolName) != nil {
		b.WriteString(" | tip: call manage_context(fold_outputs/compact_now) to trim stale outputs")
	}
	b.WriteString("</runtime-meter>")
	return b.String()
}

// attachRuntimeMeter appends meter as a standalone trailing user message so
// every persisted message and its provider KV cache breakpoints remain
// byte-identical across consecutive model calls.
func attachRuntimeMeter(call *fantasy.Call, meter string) {
	if call == nil || meter == "" || len(call.Prompt) == 0 {
		return
	}
	last := call.Prompt[len(call.Prompt)-1]
	if last.Role != fantasy.MessageRoleUser && last.Role != fantasy.MessageRoleTool {
		return
	}
	call.Prompt = append(call.Prompt, fantasy.Message{
		Role:    fantasy.MessageRoleUser,
		Content: []fantasy.MessagePart{fantasy.TextPart{Text: meter}},
	})
}
