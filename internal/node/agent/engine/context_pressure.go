package engine

import (
	"encoding/json"
	"slices"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/node/store"
)

const (
	toolOutputPressureBytes   = 96 * 1024
	mediumWindowPressureBytes = 256 * 1024
	largeWindowPressureBytes  = 512 * 1024
	hugeWindowPressureBytes   = 512 * 1024
	hotSegmentLimitBytes      = 1 << 20
	// Backstop for a provider that persistently underreports context usage.
	checkpointSafetyBytes        = 4 << 20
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

// Replay explicit folds backwards after automatic pressure. Later requests
// cannot undo an earlier pressure boundary or fold future uses of a call ID.
func foldRequestedOutputs(projected, history []canonical.Record, positions map[string]int, checkpoint int) {
	var targets map[string]bool
	for i := len(history) - 1; i > checkpoint; i-- {
		j, visible := positions[history[i].ID]
		if !visible {
			continue
		}
		m := projected[j].Message()
		if m == nil || m.Role != canonical.User {
			continue
		}
		if len(targets) != 0 {
			if shortened, ok := output.ProcessedForCalls(projected[j], history[i], targets); ok {
				projected[j] = shortened
			}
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
}

// Reserve detail for parallel requests without letting one large response
// consume the whole segment. Floors and ceilings are per answered call.
func admissionBytes(window uint64, calls int) int {
	batch := min(64*1024, pressureLimitBytes(window)/3)
	return max(4*1024, batch/max(calls, 2))
}

// Freeze eligibility at the originating reply, never from today's model or
// settings during replay. Missing measurements and paused summaries keep the
// independent byte guard. Do not extend the life of an uneconomic cache.
func deferToolFold(binding model.Binding, policy store.CompactionPolicy, history []canonical.Record, record canonical.Record) bool {
	window, m := mainContextWindow(record), record.Message()
	if !measuredToolBatch(record, m) || m.Usage.Total == nil || *m.Usage.Total < *m.Usage.Input || *m.Usage.Total > window {
		return false
	}
	// Pricing is captured when the store appends the reply. Eligibility is
	// not a price decision: replay checks the stored estimate below.
	return *m.Usage.Input > 0 && *m.Usage.CacheRead <= *m.Usage.Input &&
		m.Finish != nil && *m.Finish == canonical.Completed && m.Error == nil && completedUsageRecord(record, m) &&
		automaticTrigger(binding, policy) != 0 && automaticFailures(binding, history) < pauseAfter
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
	var screenshots screenshotHistory
	var admissions []int
	var budget, previewBudget int
	seenFiles := make(output.RepeatedPages)
	var window uint64
	pressureBytes := toolOutputPressureBytes

	var start, batchStart, olderBytes, batchBytes int
	var olderWork, batchWork int
	var windowPressure, usedWindowPressure, newTurn, deferFold bool
	var previousHot, protectTurn, missGrace, deferredTurn bool
	var previousReply canonical.Record
	oldRewrites := recordedToolRewrites(history[checkpoint+1:])
	foldOlder := func() {
		for _, original := range history[start:batchStart] {
			if j, ok := positions[original.ID]; ok {
				if shortened, ok := output.Processed(projected[j], original); ok {
					projected[j] = shortened
					usedWindowPressure = usedWindowPressure || batchStart > checkpoint && windowPressure
				}
			}
		}
		start, olderBytes, olderWork = batchStart, 0, 0
		clear(seenFiles)
	}
	finishBatch := func() {
		if batchBytes == 0 {
			return
		}
		// A finished turn need not keep its entire working set live. Count
		// completed work at the ordinary per-result cap across that boundary,
		// but use the smaller admission cost during a long tool loop.
		turnPressure := (newTurn || deferredTurn) && olderWork+batchWork >= min(pressureBytes, mediumWindowPressureBytes)
		over := olderBytes+batchBytes >= pressureBytes || turnPressure && !protectTurn
		// Only a transient miss defers the decision, for one batch.
		deferredTurn = turnPressure && missGrace && !over
		fold := over || windowPressure && !usedWindowPressure
		if deferFold {
			fold = olderBytes+batchBytes >= checkpointSafetyBytes
		}
		if batchStart > checkpoint && olderBytes > 0 && fold {
			foldOlder()
		}
		olderBytes += batchBytes
		olderWork += batchWork
		batchBytes, batchWork = 0, 0
	}
	for i, original := range history {
		if original.Kind == "compaction" {
			// Covered history is absent from positions. Only shorten retained
			// older exchanges, never the last batch or a pre-upgrade checkpoint.
			if i == checkpoint && original.Checkpoint() != nil && deferFold && batchBytes > 0 && olderBytes > 0 {
				foldOlder()
			}
			previousHot = false
			previousReply = canonical.Record{}
			deferredTurn = false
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
		if m.Role == canonical.Assistant {
			// The most recent request is often a final answer, not the last
			// tool batch. A cold final answer must also displace older hits.
			prior := previousReply
			previousReply = original
			calls := 0
			for _, block := range m.Content {
				if block.Kind == "tool_request" {
					calls++
				}
			}
			if calls == 0 {
				continue
			}
			finishBatch()
			pressureBytes = pressureLimitBytes(window)
			newTurn = olderBytes > 0 && original.Turn != history[batchStart].Turn
			batchStart, windowPressure = i, mainReplyOverHalfWindow(original, m)
			budget = admissionBytes(window, calls)
			// A single miss should not turn a transient outage into a local
			// prefix rewrite. Use only measured batches from this window. Apply
			// pressure to new previews instead, before they enter the cache.
			highHit := hotLargeBatch(original, m)
			hot := highHit
			protectTurn, missGrace = false, false
			if mainContextWindow(original) > mediumContextWindowThreshold && original.Metadata.Execution.CostAwareAdmission {
				hot, protectTurn = cacheProtection(original, m, hot)
				if newTurn && !protectTurn && !oldRewrites[original.Metadata.Execution.Observation.ID] && protectCrossTurnMiss(prior, original, m) {
					// Preserve one paid prefix, not the miss itself. Neither
					// previousHot nor the hard admitted-byte limit is relaxed.
					protectTurn, missGrace = true, true
				}
			}
			if windowPressure && window > mediumContextWindowThreshold && (hot || missGrace || previousHot && !newTurn) {
				windowPressure = false
				budget = max(4*1024, budget/2)
			} else if protectTurn && olderWork >= mediumWindowPressureBytes {
				// Reserve room for the next batch rather than paying to rebuild
				// the prefix when the completed-turn working set grows large.
				budget = max(4*1024, budget/2)
			}
			// Only the incoming batch can claim extra space. Keep charging the
			// normal admission cost even for reduced previews: some tools retain
			// their full renderer. Never compound the reserve across batches.
			previewBudget = budget
			// Above the ordinary cap the segment has already earned the reserve.
			// Retain it through modest dips instead of flapping around 90%.
			x := original.Metadata.Execution
			deferFold = x != nil && x.FoldAtCompaction && (protectTurn && !missGrace || x.PreservePaidSegment)
			reserve := x != nil && x.HotPrefixReserve && x.CostAwareAdmission && protectTurn && (highHit || olderBytes >= pressureBytes)
			if reserve {
				pressureBytes = hotSegmentLimitBytes
			}
			if (deferFold || reserve) && olderBytes >= mediumWindowPressureBytes {
				previewBudget = max(4<<10, min(8<<10, (32<<10)/calls))
			}
			if x != nil && x.CostAwareAdmission && x.ColdPreviewBytes >= 4<<10 && x.ColdPreviewBytes < uint32(previewBudget) {
				previewBudget = int(x.ColdPreviewBytes)
			}
			previousHot = hot
		} else if m.Role == canonical.User {
			for k, block := range m.Content {
				result, ok := block.Data.(*canonical.ToolResponse)
				if !ok || result == nil {
					continue
				}
				if len(result.Attachments) != 0 {
					screenshots.add(projected, j, k, batchStart, original, result)
				}
				raw := result.Result.Value
				work := min(len(raw), output.MaxBytes)
				cost := work
				if budget > 0 && result.Status == canonical.ToolSuccess && result.Format == canonical.JSON && len(result.Attachments) == 0 && len(result.Result.Assets) == 0 {
					switch result.Name {
					case "read_session", "search_session", "read_tool_output", "read_command":
						// Recovery pages retain the normal output limits.
					default:
						if cost > previewBudget {
							if admissions == nil {
								admissions = make([]int, len(history))
							}
							admissions[i] = previewBudget
							cost = min(budget, cost)
						}
					}
					// Exact duplicate pages normally cost just an unchanged-read
					// receipt. Only the final renderer decides which rows are visible.
					if result.Name == "read_file" && seenFiles.Seen(result.Revision, raw) {
						cost, work = min(cost, 512), min(work, 512)
					}
				}
				batchBytes += cost
				batchWork += work
			}
		}
	}
	finishBatch()
	foldRequestedOutputs(projected, history, positions, checkpoint)
	// Only render previews for the surviving segment. Folded records never
	// have to be expanded or decoded a second time on warm or cold replay.
	for i, budget := range admissions {
		if budget != 0 && i >= start {
			j := positions[history[i].ID]
			projected[j] = output.Admit(projected[j], history[i], budget)
		}
	}
}

// CacheRead is a subset of Input. Require a valid 90% hit without rounding
// the ratio up or multiplying untrusted token counts.
func hotLargeBatch(record canonical.Record, m *canonical.Message) bool {
	if mainContextWindow(record) <= mediumContextWindowThreshold || m.Usage == nil || m.Usage.Input == nil || m.Usage.CacheRead == nil || m.Error != nil || !completedUsageRecord(record, m) {
		return false
	}
	input, cached := *m.Usage.Input, *m.Usage.CacheRead
	return input != 0 && cached <= input && input-cached <= input/10
}

func mainReplyOverHalfWindow(record canonical.Record, m *canonical.Message) bool {
	if m.Finish == nil || *m.Finish != canonical.Completed || m.Error != nil || m.Usage == nil || m.Usage.Input == nil {
		return false
	}
	window := mainContextWindow(record)
	if window == 0 {
		return false
	}
	// A soft threshold for large windows, not a compaction deadline.
	effective := min(window, store.DefaultMaxAutoCompactionTokens)
	if effective > mediumContextWindowThreshold {
		return *m.Usage.Input >= (effective*65+99)/100
	}
	if effective > smallContextWindowThreshold {
		return *m.Usage.Input*100 >= effective*60
	}
	return *m.Usage.Input >= (effective+1)/2
}
