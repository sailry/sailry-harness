package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
)

const (
	clockTimeTool  = "clock_curr_time"
	clockSleepTool = "clock_sleep"
	maxClockSleep  = 12 * time.Hour
)

func isClockTool(name string) bool {
	return name == clockTimeTool || name == clockSleepTool
}

func (p longTask) localClock() bool {
	return p.mode == model.PersistentManaged || p.mode == model.PersistentCodex
}

// Local clocks use the ordinary read-only tool step. Its context is cancelled
// by guidance, stop, shutdown or the original turn deadline. No polling loop
// or additional background job is needed.
func (r *Runtime) clockTools(x *execution) []Tool {
	if x.persistence.mode == "" {
		return nil
	}
	sleepSchema := fmt.Sprintf(`{"type":"object","properties":{"duration_ms":{"type":"integer","minimum":1,"maximum":%d}},"required":["duration_ms"],"additionalProperties":false}`, maxClockSleep.Milliseconds())
	read := jsonTool(clockTimeTool, "Read current UTC time and remaining turn budget in milliseconds. Use only when timing matters.", `{"type":"object","properties":{},"additionalProperties":false}`, true, true, func(ctx context.Context, _ canonical.ToolRequest) ToolResult {
		if ctx.Err() != nil || !x.persistence.localClock() {
			return invalidTool("local clock is not active")
		}
		now := r.clock.Now()
		return ToolResult{Value: map[string]any{
			"current_time": now.UTC().Format(time.RFC3339Nano),
			"remaining_ms": max(0, x.persistence.deadline.Sub(now).Milliseconds()),
		}}
	})
	sleep := jsonTool(clockSleepTool, "Wait for a known delay within this turn's remaining budget. New guidance interrupts the wait. Prefer the operation's own completion signal. Never wait after finishing.", sleepSchema, true, false, func(ctx context.Context, call canonical.ToolRequest) ToolResult {
		if ctx.Err() != nil || !x.persistence.localClock() {
			return invalidTool("local clock is not active")
		}
		var args struct {
			DurationMs int64 `json:"duration_ms"`
		}
		if json.Unmarshal(call.Arguments, &args) != nil || args.DurationMs < 1 || args.DurationMs > maxClockSleep.Milliseconds() {
			return invalidTool("invalid clock sleep duration")
		}
		start := r.clock.Now()
		delay := time.Duration(args.DurationMs) * time.Millisecond
		if delay >= x.persistence.deadline.Sub(start) {
			return invalidTool("wait would reach the task deadline")
		}
		if err := r.clock.Sleep(ctx, delay); err != nil && !Steered(ctx) {
			return toolFault(err)
		}
		return ToolResult{Value: map[string]any{
			"elapsed_ms":  max(0, r.clock.Now().Sub(start).Milliseconds()),
			"interrupted": Steered(ctx),
		}}
	})
	return []Tool{read, sleep}
}
