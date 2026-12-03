package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func updatePlanTool() Tool {
	return jsonTool(operations.UpdatePlanTool, "Record a full ordered plan snapshot for substantial multi-step work, including unchanged steps; skip for simple or small changes. Batch with independent real tool calls in the same turn; do not use a standalone call to create a plan. Update the plan alongside tool calls whenever a phase completes, and before your final reply settle any open plan (marking verified steps completed and unrun or dropped steps pending or skipped rather than leaving them in_progress); a standalone call is allowed to close an existing plan after reading the final verification result when no other tool calls remain. Parallel steps may all be in_progress. Mark a step completed only after the work and required checks are verified. A matching successful result confirms that the snapshot was recorded. This tool does not execute or approve work or replace an assistant progress update.", operations.UpdatePlanSchema(), true, true,
		func(_ context.Context, call canonical.ToolRequest) ToolResult {
			var progress protocol.ConversationProgress
			if err := json.Unmarshal(call.Arguments, &progress); err != nil || !store.ValidAgentProgress(progress) {
				return invalidTool("invalid task progress")
			}
			return ToolResult{Value: map[string]protocol.ConversationProgress{"progress": progress}}
		})
}

const stalePlanReminderInterval = 5

// stalePlanReminder returns a lightweight progress reminder once a turn has
// run at least stalePlanReminderInterval tool-calling model steps since the
// last successful update_plan snapshot. Returning a bucketed reminder keeps
// prompt.Pending quiet between multiples of the interval so prompt caches stay warm.
func stalePlanReminder(records []canonical.Record, turn protocol.TurnID, plan *protocol.ConversationProgress) string {
	if plan == nil || len(plan.Steps) == 0 {
		return ""
	}
	steps := 0
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if record.Turn != turn {
			break
		}
		message := record.Message()
		if message == nil {
			continue
		}
		if record.Provenance.Author == "tool" && message.Role == canonical.User {
			updated := false
			for _, block := range message.Content {
				if resp, ok := block.Data.(*canonical.ToolResponse); ok && resp != nil &&
					operations.IsUpdatePlanTool(resp.Name) && resp.Status == canonical.ToolSuccess {
					updated = true
					break
				}
			}
			if updated {
				break
			}
		}
		if record.Provenance.Author == "assistant" && message.Role == canonical.Assistant {
			for _, block := range message.Content {
				if req, ok := block.Data.(*canonical.ToolRequest); ok && req != nil {
					steps++
					break
				}
			}
		}
	}
	bucket := steps / stalePlanReminderInterval
	if bucket == 0 {
		return ""
	}
	done := 0
	for _, step := range plan.Steps {
		if step.State == protocol.ConversationProgressStateCompleted || step.State == protocol.ConversationProgressStateSkipped {
			done++
		}
	}
	return fmt.Sprintf("Progress reminder (%d/%d steps settled, %d tool steps since last update_plan): if work advanced, batch an update_plan snapshot with your next tool call, and settle all completed or skipped steps before your final reply.", done, len(plan.Steps), bucket*stalePlanReminderInterval)
}
