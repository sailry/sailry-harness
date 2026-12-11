package engine

import (
	"encoding/json"
	"slices"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/node/store"
)

const (
	toolOutputPressureBytes      = 96 * 1024
	mediumWindowPressureBytes    = 256 * 1024
	largeWindowPressureBytes     = 512 * 1024
	hugeWindowPressureBytes      = 512 * 1024
	smallContextWindowThreshold  = 64_000
	mediumContextWindowThreshold = 256_000
	largeContextWindowThreshold  = 512_000
)

func mainContextWindow(record canonical.Record) uint64 {
	x := record.Metadata.Execution
	if x == nil || x.Purpose == nil || *x.Purpose != canonical.PurposeMain || x.Observation == nil || x.Observation.ContextLimit == nil {
		return 0
	}
	return uint64(*x.Observation.ContextLimit)
}

func pressureLimitBytes(window uint64) int {
	switch {
	case window > largeContextWindowThreshold:
		return hugeWindowPressureBytes
	case window > mediumContextWindowThreshold:
		return largeWindowPressureBytes
	case window > smallContextWindowThreshold:
		return mediumWindowPressureBytes
	default:
		return toolOutputPressureBytes
	}
}

// explicitFoldCalls extracts call IDs the model explicitly asked to fold via
// manage_context(action="fold_outputs") since the latest compaction checkpoint.
func explicitFoldCalls(history []canonical.Record, checkpoint int) map[string]bool {
	var targets map[string]bool
	for i := checkpoint + 1; i < len(history); i++ {
		m := history[i].Message()
		if m == nil || m.Role != canonical.User {
			continue
		}
		for _, block := range m.Content {
			res, ok := block.Data.(*canonical.ToolResponse)
			if !ok || res == nil || res.Name != manageContextToolName || res.Status != canonical.ToolSuccess {
				continue
			}
			var payload struct {
				Action string   `json:"action"`
				Folded []string `json:"folded"`
			}
			if json.Unmarshal(res.Result.Value, &payload) != nil || payload.Action != "fold_outputs" || len(payload.Folded) == 0 {
				continue
			}
			if targets == nil {
				targets = make(map[string]bool, len(payload.Folded))
			}
			for _, id := range payload.Folded {
				if id != "" {
					targets[id] = true
				}
			}
		}
	}
	return targets
}

// Replay pressure at answered batch boundaries to keep already shortened
// results stable as history grows. Each boundary protects its newest batch.
func projectContextPressure(projected, history []canonical.Record, tools []fantasy.FunctionTool) {
	if !slices.ContainsFunc(tools, func(t fantasy.FunctionTool) bool { return t.Name == "read_tool_output" }) {
		return
	}
	checkpoint := -1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Kind == "compaction" {
			checkpoint = i
			break
		}
	}
	positions := make(map[string]int, len(projected))
	for i := range projected {
		positions[projected[i].ID] = i
	}
	if explicit := explicitFoldCalls(history, checkpoint); len(explicit) > 0 {
		for _, original := range history[checkpoint+1:] {
			if j, ok := positions[original.ID]; ok {
				if shortened, ok := output.ProcessedForCalls(projected[j], original, explicit); ok {
					projected[j] = shortened
				}
			}
		}
	}
	var window uint64
	pressureBytes := toolOutputPressureBytes

	var start, batchStart, olderBytes, batchBytes int
	var windowPressure, usedWindowPressure bool
	finishBatch := func() {
		if batchBytes == 0 {
			return
		}
		if batchStart > checkpoint && olderBytes > 0 && (olderBytes+batchBytes >= pressureBytes || windowPressure && !usedWindowPressure) {
			for _, original := range history[start:batchStart] {
				if j, ok := positions[original.ID]; ok {
					if shortened, ok := output.Processed(projected[j], original); ok {
						projected[j] = shortened
						usedWindowPressure = usedWindowPressure || windowPressure
					}
				}
			}
			start, olderBytes = batchStart, 0
		}
		olderBytes += batchBytes
		batchBytes = 0
	}
	for i, original := range history {
		if original.Kind == "compaction" {
			window = 0
		}
		j, visible := positions[original.ID]
		if !visible {
			continue
		}
		m := projected[j].Message()
		if m == nil {
			continue
		}
		if observed := mainContextWindow(original); observed != 0 {
			window = observed
		}
		if m.Role == canonical.Assistant && slices.ContainsFunc(m.Content, func(b canonical.Block) bool { return b.Kind == "tool_request" }) {
			finishBatch()
			pressureBytes = pressureLimitBytes(window)
			// A new turn can fold finished work earlier while a large single
			// turn keeps its working set and its cached request prefix.
			if olderBytes > 0 && original.Turn != history[batchStart].Turn {
				pressureBytes = min(pressureBytes, mediumWindowPressureBytes)
			}
			batchStart, windowPressure = i, mainReplyOverHalfWindow(original, m)
		} else if m.Role == canonical.User {
			for _, block := range m.Content {
				if result, ok := block.Data.(*canonical.ToolResponse); ok {
					batchBytes += min(len(result.Result.Value), output.MaxBytes)
				}
			}
		}
	}
	finishBatch()
}

func mainReplyOverHalfWindow(record canonical.Record, m *canonical.Message) bool {
	if m.Finish == nil || *m.Finish != canonical.Completed || m.Error != nil || m.Usage == nil || m.Usage.Input == nil {
		return false
	}
	window := mainContextWindow(record)
	if window == 0 {
		return false
	}
	// Align pressure folding with the default auto-compaction ceiling so huge
	// windows (e.g. 1M) fold stale tool outputs around ~260k tokens before
	// hitting the 400k full semantic compaction boundary.
	effective := min(window, store.DefaultMaxAutoCompactionTokens)
	if effective > mediumContextWindowThreshold {
		return *m.Usage.Input*100 >= effective*65
	}
	if effective > smallContextWindowThreshold {
		return *m.Usage.Input*100 >= effective*60
	}
	return *m.Usage.Input >= (effective+1)/2
}
