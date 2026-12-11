package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
)

const (
	manageContextToolName       = "manage_context"
	maxVoluntaryCompactionsTurn = 2
	maxManageContextFoldCallIDs = 64
	maxManageContextFocusBytes  = 512
)

const manageContextSchema = `{"type":"object","additionalProperties":false,"required":["action"],"properties":{"action":{"type":"string","enum":["fold_outputs","compact_now"],"description":"fold_outputs folds specified prior large tool outputs (>1KB) into compact read_tool_output references; compact_now schedules a semantic handoff compaction before the next step."},"call_ids":{"type":"array","items":{"type":"string","minLength":1},"maxItems":64,"description":"Tool call IDs of large finished outputs (>1KB) to fold when action is fold_outputs."},"focus":{"type":"string","maxLength":512,"description":"Optional brief focus note describing key facts or decisions to retain during compact_now."}}}`

func (r *Runtime) manageContextTool(x *execution) Tool {
	return jsonTool(
		manageContextToolName,
		"Actively manage conversation context. Use fold_outputs with call_ids to fold finished large tool outputs (>1KB) into compact references (originals remain readable via read_tool_output; avoid folding tiny outputs to preserve prompt cache), or compact_now with an optional focus note at natural phase boundaries.",
		manageContextSchema,
		true,
		false,
		func(ctx context.Context, call canonical.ToolRequest) ToolResult {
			if ctx.Err() != nil || x.ctx.Err() != nil {
				return invalidTool("context management invocation is no longer active")
			}
			var args struct {
				Action  string   `json:"action"`
				CallIDs []string `json:"call_ids"`
				Focus   string   `json:"focus"`
			}
			if json.Unmarshal(call.Arguments, &args) != nil {
				return invalidTool("invalid manage_context arguments")
			}
			switch args.Action {
			case "fold_outputs":
				if len(args.CallIDs) == 0 || len(args.CallIDs) > maxManageContextFoldCallIDs {
					return invalidTool("fold_outputs requires 1 to 64 call_ids")
				}
				seen := make(map[string]bool, len(args.CallIDs))
				ids := make([]string, 0, len(args.CallIDs))
				for _, raw := range args.CallIDs {
					id := strings.TrimSpace(raw)
					if id == "" || seen[id] {
						continue
					}
					seen[id] = true
					ids = append(ids, id)
				}
				if len(ids) == 0 {
					return invalidTool("fold_outputs requires at least one non-empty call_id")
				}
				if x.sessionRoute {
					return ToolResult{Value: map[string]any{
						"action":  "fold_outputs",
						"folded":  []string{},
						"skipped": ids,
						"note":    "external session route manages its own context",
					}}
				}
				state, err := r.load(ctx, x.inv.Session.ID)
				if err != nil {
					return toolFault(err)
				}
				checkpoint := -1
				for i := len(state.Records) - 1; i >= 0; i-- {
					if state.Records[i].Kind == "compaction" {
						checkpoint = i
						break
					}
				}
				foldable := map[string]bool{}
				for _, rec := range state.Records[checkpoint+1:] {
					m := rec.Message()
					if m == nil || m.Role != canonical.User {
						continue
					}
					for _, block := range m.Content {
						res, ok := block.Data.(*canonical.ToolResponse)
						if !ok || res == nil || !seen[res.ID] {
							continue
						}
						if _, folded := output.ProcessedForCalls(rec, rec, map[string]bool{res.ID: true}); folded {
							foldable[res.ID] = true
						}
					}
				}
				folded := make([]string, 0, len(foldable))
				skipped := make([]string, 0, len(ids))
				for _, id := range ids {
					if foldable[id] {
						folded = append(folded, id)
					} else {
						skipped = append(skipped, id)
					}
				}
				slices.Sort(folded)
				return ToolResult{Value: map[string]any{
					"action":  "fold_outputs",
					"folded":  folded,
					"skipped": skipped,
				}}
			case "compact_now":
				focus := strings.TrimSpace(args.Focus)
				if len(focus) > maxManageContextFocusBytes || !utf8.ValidString(focus) {
					return invalidTool("focus must be valid UTF-8 up to 512 bytes")
				}
				if x.sessionRoute {
					return ToolResult{Value: map[string]any{
						"action":    "compact_now",
						"scheduled": false,
						"reason":    "external session route manages its own context",
					}}
				}
				if x.compactRequests >= maxVoluntaryCompactionsTurn {
					return ToolResult{Value: map[string]any{
						"action":    "compact_now",
						"scheduled": false,
						"reason":    "voluntary compaction limit reached for this turn",
					}}
				}
				x.compactRequested = true
				x.compactFocus = focus
				x.compactRequests++
				return ToolResult{Value: map[string]any{
					"action":    "compact_now",
					"scheduled": true,
					"focus":     focus,
				}}
			default:
				return invalidTool("action must be fold_outputs or compact_now")
			}
		},
	)
}
