package engine

import (
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Records already written under cost-aware admission have no separate miss
// policy bit. A subsequent wire comparison can attest that the old projection
// actually removed tool items. Do not reopen those folds on replay.
func recordedToolRewrites(records []canonical.Record) map[string]bool {
	var rewritten map[string]bool
	for i := range records {
		x := records[i].Metadata.Execution
		if x == nil || x.Observation == nil {
			continue
		}
		for _, a := range x.Observation.Attempts {
			b := a.ResponsesBoundary
			if b == nil || b.PreviousRequestID == "" || b.PreviousTurn != (protocol.TurnID{}) {
				continue
			}
			for _, change := range b.InputChanges {
				if change.Kind == protocol.ConversationResponsesInputToolOutput && change.Removed.Items > 0 {
					if rewritten == nil {
						rewritten = make(map[string]bool)
					}
					rewritten[b.PreviousRequestID] = true
				}
			}
		}
	}
	return rewritten
}

// protectCrossTurnMiss grants a single grace batch after a valuable reply.
// For a partial hit, require both the new policy marker and wire evidence.
// The preceding reply may be a final answer (no admission policy of its own).
func protectCrossTurnMiss(previous, current canonical.Record, m *canonical.Message) bool {
	window := mainContextWindow(current)
	if previous.Turn == current.Turn || window <= mediumContextWindowThreshold || mainContextWindow(previous) != window {
		return false
	}
	p, c := previous.Metadata.Execution, current.Metadata.Execution
	if !c.CostAwareAdmission || p.Observation.Model == "" || p.Observation.Model != c.Observation.Model ||
		(p.Source == nil) != (c.Source == nil) || p.Source != nil && *p.Source != *c.Source {
		return false
	}
	prior := previous.Message()
	if prior == nil || prior.Model != nil && *prior.Model != p.Observation.Model || m.Model != nil && *m.Model != c.Observation.Model {
		return false
	}
	if m.Finish == nil || *m.Finish != canonical.Completed || m.Error != nil || !completedUsageRecord(current, m) ||
		m.Usage == nil || m.Usage.Input == nil || m.Usage.CacheRead == nil ||
		m.Usage.CacheWrite != nil && *m.Usage.CacheWrite > *m.Usage.Input {
		return false
	}
	partial := *m.Usage.CacheRead != 0
	if partial && (c.ColdPreviewBytes == 0 || coldPreviewBytes(current, m) == 0) {
		return false
	}
	_, valuable := cacheProtection(previous, prior, hotLargeBatch(previous, prior))
	if !valuable || *m.Usage.Input < *prior.Usage.Input || *m.Usage.Input > window {
		return false
	}
	// When present, the wire comparison is stronger evidence than token
	// counts. Permit a changing final item but not a different tool prefix.
	if attempts := c.Observation.Attempts; len(attempts) != 0 {
		last := attempts[len(attempts)-1]
		if !last.CacheReported || last.Usage != nil && (last.Usage.CachedInput != *m.Usage.CacheRead || last.Usage.Input != *m.Usage.Input) {
			return false
		}
		// Restart comparisons are diagnostic only. Admit and replay the same
		// context as a cold start without a checkpoint.
		if b := last.ResponsesBoundary; b != nil && !b.AfterRestart {
			if partial && !samePaidPrefix(b) {
				return false
			}
			return b.PreviousRequestID != "" && b.PreviousRequestID == p.Observation.ID && b.PreviousTurn == previous.Turn &&
				(b.PreviousInputTokens == nil || *b.PreviousInputTokens == *prior.Usage.Input) &&
				(b.PreviousCachedInput == nil || *b.PreviousCachedInput == *prior.Usage.CacheRead) &&
				(b.InstructionsEqual || b.RuntimeMeterOnly) && b.ToolsEqual && b.CacheOptionsEqual && b.SharedInputItems > 0 &&
				b.SharedInputItems <= b.PreviousInputItems && b.PreviousInputItems-b.SharedInputItems <= 1
		}
	}
	return !partial
}

// A nearly identical item count can hide a large replacement at the tail.
// For partial hits also require at least 99% of the old serialized input.
func samePaidPrefix(b *protocol.ConversationResponsesBoundary) bool {
	if b.CacheKeyState != "equal" || b.InputItemBytes == nil || b.SharedInputBytes == nil || b.InputReorderIncomplete || b.SharedInputItems > b.InputItems {
		return false
	}
	if t := b.Transport; t != nil && (!t.RouteEqual || !t.AffinityEqual || t.PreviousStatus != 200) {
		return false
	}
	prev, shared := b.InputItemBytes.Previous, *b.SharedInputBytes
	return prev > 0 && shared <= prev && shared <= b.InputItemBytes.Current && prev-shared <= prev/100
}

// A checkpoint-bound segment can already exceed the ordinary byte cap. For
// one cold batch, keep its existing limit only when the transport confirms
// that the entire previous, valuable request survived. Never chain misses.
func preservePaidSegment(history []canonical.Record, current canonical.Record) bool {
	x := current.Metadata.Execution
	if x == nil || !x.FoldAtCompaction || x.ColdPreviewBytes == 0 || !measuredToolBatch(current, current.Message()) {
		return false
	}
	b := x.Observation.Attempts[0].ResponsesBoundary
	usage := current.Message().Usage
	// A reduced parallel preview alone does not earn or consume miss grace.
	if !expensiveCacheMiss(b, *usage.Input, *usage.CacheRead) {
		return false
	}
	if b == nil || b.AfterRestart || b.PreviousRequestID == "" || b.PreviousInputTokens == nil || b.PreviousCachedInput == nil ||
		b.Transport == nil || !b.ToolsEqual || !b.CacheOptionsEqual || !b.OtherFieldsEqual || (!b.InstructionsEqual && !b.RuntimeMeterOnly) ||
		b.PreviousInputItems == 0 || b.SharedInputItems != b.PreviousInputItems || b.InputItems <= b.PreviousInputItems ||
		!samePaidPrefix(b) || *b.SharedInputBytes != b.InputItemBytes.Previous || b.InputItemBytes.Current <= b.InputItemBytes.Previous ||
		*usage.Input < *b.PreviousInputTokens {
		return false
	}
	for i := len(history) - 1; i >= 0; i-- {
		prior := history[i]
		if prior.Kind == "compaction" {
			return false
		}
		m := prior.Message()
		if m == nil || m.Role != canonical.Assistant {
			continue
		}
		p := prior.Metadata.Execution
		if !measuredToolBatch(prior, m) || !p.FoldAtCompaction || p.PreservePaidSegment || mainContextWindow(prior) != mainContextWindow(current) ||
			(prior.Turn != current.Turn && b.PreviousTurn != prior.Turn) || (p.Source == nil) != (x.Source == nil) || p.Source != nil && *p.Source != *x.Source ||
			p.Observation.ID != b.PreviousRequestID || p.Observation.Model != x.Observation.Model ||
			*m.Usage.Input != *b.PreviousInputTokens || *m.Usage.CacheRead != *b.PreviousCachedInput || !hotLargeBatch(prior, m) {
			return false
		}
		_, valuable := cacheProtection(prior, m, true)
		return valuable
	}
	return false
}

// Compare only consecutive, append-only requests in one turn. Never infer
// cache loss from a session-wide average or from input size alone.
func growingCacheTail(b *protocol.ConversationResponsesBoundary, input uint64) bool {
	if b == nil || b.AfterRestart || b.PreviousRequestID == "" || b.PreviousTurn != (protocol.TurnID{}) ||
		b.PreviousCachedInput == nil || b.PreviousInputTokens == nil ||
		(!b.InstructionsEqual && !b.RuntimeMeterOnly) || !b.ToolsEqual || !b.CacheOptionsEqual || !b.OtherFieldsEqual ||
		b.PreviousInputItems == 0 || b.SharedInputItems != b.PreviousInputItems || b.InputItems <= b.SharedInputItems ||
		!samePaidPrefix(b) || *b.SharedInputBytes != b.InputItemBytes.Previous || b.InputItemBytes.Current <= b.InputItemBytes.Previous {
		return false
	}
	return *b.PreviousCachedInput <= *b.PreviousInputTokens && *b.PreviousInputTokens < input
}

func stalledCacheTail(b *protocol.ConversationResponsesBoundary, input, cached uint64) bool {
	if !growingCacheTail(b, input) || *b.PreviousCachedInput != cached || cached > input {
		return false
	}
	previous := *b.PreviousInputTokens
	// Require at least 12k previously uncached tokens and a current tail
	// of at least 20k and 20% of input. Small appends alone are normal.
	return previous-cached >= 12_000 && input-cached >= 20_000 && input-cached >= input/5
}

// Only a cold request or a persistently stalled nonzero counter can
// qualify for miss protection. Zero reads keep the full cold threshold.
func expensiveCacheMiss(b *protocol.ConversationResponsesBoundary, input, cached uint64) bool {
	return cached <= input/4 && input-cached >= 32_000 || cached != 0 && stalledCacheTail(b, input, cached)
}

// Discount newly appended work before treating a growing miss as a
// recurring cost. Cache reads may advance but still leave much of the
// previous request uncached. Require at least 8k of that old input on both
// requests, and a gap growing by at least 2k and half the append.
func parallelPreviewBudget(b *protocol.ConversationResponsesBoundary, input, cached uint64) int {
	if cached == 0 || !growingCacheTail(b, input) || b.Transport == nil {
		return 0
	}
	previous, read := *b.PreviousInputTokens, *b.PreviousCachedInput
	priorGap := previous - read
	if priorGap < 8_000 || cached >= previous {
		return 0
	}
	gap, growth := input-cached, input-previous
	if turnHit(previous, read) && turnHit(input, cached) && previous-cached >= 8_000 &&
		gap >= priorGap+2_000 && gap-priorGap >= (growth+1)/2 {
		return 24 << 10
	}
	// Preserve the previous fallback for a large absolute regression.
	if cached < read && gap >= 16_000 {
		return 32 << 10
	}
	return 0
}

// coldPreviewBytes limits only future additions to an expensive context. A
// missing cache counter, a cache fill or a small uncached tail is not a miss.
// Never change the representation of a result on a later hit or miss.
func coldPreviewBytes(record canonical.Record, m *canonical.Message) uint32 {
	window := mainContextWindow(record)
	if window <= mediumContextWindowThreshold || m.Finish == nil || *m.Finish != canonical.Completed || m.Error != nil || !completedUsageRecord(record, m) {
		return 0
	}
	u := m.Usage
	if u == nil || u.Input == nil || u.CacheRead == nil || u.CacheWrite != nil && *u.CacheWrite != 0 {
		return 0
	}
	input, cached := *u.Input, *u.CacheRead
	if input > window || cached > input {
		return 0
	}
	var boundary *protocol.ConversationResponsesBoundary
	if attempts := record.Metadata.Execution.Observation.Attempts; len(attempts) != 0 {
		last := attempts[len(attempts)-1]
		if !last.CacheReported || last.Usage != nil && (last.Usage.Input != input || last.Usage.CachedInput != cached) {
			return 0
		}
		if len(attempts) == 1 && last.Outcome == protocol.ConversationObservationOutcomeSucceeded {
			boundary = last.ResponsesBoundary
		}
	}
	batch := 32 << 10
	parallelOnly := !expensiveCacheMiss(boundary, input, cached)
	if parallelOnly {
		batch = parallelPreviewBudget(boundary, input, cached)
		if batch == 0 || !measuredToolBatch(record, m) {
			return 0
		}
	}
	calls := 0
	for _, b := range m.Content {
		if b.Kind == "tool_request" {
			calls++
		}
	}
	if calls == 0 || parallelOnly && calls == 1 {
		return 0
	}
	return uint32(max(4<<10, min(12<<10, batch/calls)))
}

// Decide once, before the tool results arrive. Re-evaluating old batches under
// this policy would expand already folded results and break the next prefix.
func hotPrefixReserve(record canonical.Record, m *canonical.Message) bool {
	if mainReplyOverHalfWindow(record, m) || !measuredToolBatch(record, m) {
		return false
	}
	// Use the existing 85% turn threshold as the floor for continuing a
	// reserve. Starting one still requires a 90% hit in the projection.
	input, cached := *m.Usage.Input, *m.Usage.CacheRead
	if !turnHit(input, cached) {
		return false
	}
	_, valuable := cacheProtection(record, m, false)
	return valuable
}

func measuredToolBatch(record canonical.Record, m *canonical.Message) bool {
	if mainContextWindow(record) <= mediumContextWindowThreshold || m == nil || m.Usage == nil || m.Usage.Input == nil || m.Usage.CacheRead == nil {
		return false
	}
	x := record.Metadata.Execution
	if x.Retry != nil || len(x.Observation.Attempts) != 1 {
		return false
	}
	a := x.Observation.Attempts[0]
	return a.Index == 1 && a.Outcome == protocol.ConversationObservationOutcomeSucceeded && a.CacheReported &&
		a.Usage != nil && a.Usage.Input == *m.Usage.Input && a.Usage.CachedInput == *m.Usage.CacheRead
}

func turnHit(input, cached uint64) bool {
	return input > 0 && cached <= input && input-cached <= input/20*3+(input%20)*3/20
}

// cacheProtection evaluates the measured value of keeping the paid prefix.
// Replay must use the estimate recorded with this reply, never today's prices.
func cacheProtection(record canonical.Record, m *canonical.Message, hot bool) (window, turn bool) {
	if m.Finish == nil || *m.Finish != canonical.Completed || m.Error != nil || !completedUsageRecord(record, m) {
		return false, false
	}
	usage := m.Usage
	if usage == nil || usage.Input == nil || usage.CacheRead == nil {
		return false, false
	}
	input, read := *usage.Input, *usage.CacheRead
	if input == 0 || read > input || input-read > input/2 {
		return false, false
	}
	write := uint64(0)
	if usage.CacheWrite != nil {
		write = *usage.CacheWrite
	}
	if write > input-read {
		return false, false
	}
	// Without usable pricing keep the 90% window policy. The earlier turn
	// boundary uses raw work, not admitted bytes, so protect it from 85% up.
	unpricedTurn := turnHit(input, read)
	fresh := input - read - write
	if fresh == 0 || usage.Pricing == nil || usage.Pricing.Estimate == nil {
		return hot, unpricedTurn
	}
	cost := usage.Pricing.Estimate
	b := cost.Breakdown
	if cost.Responses != 1 || b == nil || b.Input <= 1 || b.Input > cost.UsdMicros || b.CacheRead > cost.UsdMicros-b.Input ||
		b.CacheWrite > cost.UsdMicros-b.Input-b.CacheRead || b.Output != cost.UsdMicros-b.Input-b.CacheRead-b.CacheWrite || write == 0 && b.CacheWrite != 0 {
		return hot, unpricedTurn
	}
	// Estimate the share of a cold input bill saved by this cache hit.
	// Exclude cache creation from ordinary tokens and charge its premium.
	// Allow one microdollar of rounding per bucket against preservation.
	unit := (float64(b.Input) - 1) / float64(fresh)
	savings := float64(read)*unit - (float64(b.CacheRead) + 1)
	if write != 0 {
		savings -= max(0, float64(b.CacheWrite)+1-float64(write)*unit)
	}
	// Protect a prefix worth at least half a cold input. The hard byte limit,
	// explicit folds and semantic compaction always take precedence.
	protect := savings >= 0.5*float64(input)*unit
	return protect, protect
}
