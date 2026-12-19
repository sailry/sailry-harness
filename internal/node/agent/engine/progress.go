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

const planReceiptKey = "sailry.plan_recorded"

func updatePlanTool() Tool {
	// The schema already specifies full snapshots, phase updates and final closure.
	return jsonTool(operations.UpdatePlanTool, "For substantial multi-step work only. Create plans with independent tool calls, never alone. Parallel steps may be in_progress. Verify work and required checks before marking steps completed. A matching success confirms recording, not approval or execution. Report progress too.", operations.UpdatePlanSchema(), true, true,
		func(_ context.Context, call canonical.ToolRequest) ToolResult {
			var progress protocol.ConversationProgress
			if err := json.Unmarshal(call.Arguments, &progress); err != nil || !store.ValidAgentProgress(progress) {
				return invalidTool("invalid task progress")
			}
			return ToolResult{
				Value: map[string]protocol.ConversationProgress{"progress": progress},
				Meta:  &map[string]json.RawMessage{planReceiptKey: json.RawMessage(`true`)},
			}
		})
}

// The call already carries the full snapshot. Keep the verified plan in
// turn context, and acknowledge it once instead of echoing it a third time.
// Only touch detached model copies of new receipts: replay of earlier calls
// must keep its original prefix, and the store still needs the full result.
func projectPlanReceipts(records []canonical.Record) {
	for i := range records {
		if records[i].Provenance.Author != "tool" {
			continue
		}
		m := records[i].Message()
		if m == nil || m.Role != canonical.User {
			continue
		}
		for _, block := range m.Content {
			res, ok := block.Data.(*canonical.ToolResponse)
			if !ok || res == nil || res.Meta == nil || !operations.IsUpdatePlanTool(res.Name) ||
				res.Status != canonical.ToolSuccess || res.Format != canonical.JSON ||
				string((*res.Meta)[planReceiptKey]) != "true" || len(res.Attachments) != 0 || len(res.Result.Assets) != 0 {
				continue
			}
			res.Result.Value = json.RawMessage(`{"recorded":true}`)
		}
	}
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
