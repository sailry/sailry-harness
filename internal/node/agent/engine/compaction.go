// Adapted from Goose ee8500d5 and 14741e9a (Apache-2.0).
// See ../model/LICENSE.goose.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	handoff "github.com/sailry/sailry-harness/internal/node/agent/compact"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/agent/tokens"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func capturedModel(binding model.Binding) protocol.ConversationModel {
	for _, candidate := range binding.Provider.Models {
		if candidate.ID == binding.Config.Model {
			return candidate
		}
	}
	// An unlisted model declares no capabilities; only its window is known.
	selected := protocol.DefaultConversationModel()
	selected.ID, selected.Context = binding.Config.Model, model.ContextLimit(binding)
	return selected
}
func contextTokens(records []canonical.Record) uint64 {
	start := 0
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Kind == "compaction" {
			start = i
			break
		}
	}
	for i := len(records) - 1; i >= start; i-- {
		message := records[i].MutableMessage()
		if message == nil || message.Usage == nil || !usageReported(*message.Usage) {
			continue
		}
		if compactionUsage(records[i]) {
			if records[i].Kind == "compaction" {
				break
			}
			continue
		}
		// An interrupted, cancelled, or failed attempt (or a hidden non-visible
		// observation) did not establish a new context baseline; keep scanning
		// for the last completed measured step.
		if !completedUsageRecord(records[i], message) {
			continue
		}
		if message.Usage.Total != nil {
			used := *message.Usage.Total
			if message.Usage.Input != nil && message.Usage.Output != nil && message.Usage.Reasoning != nil &&
				!hasSignedReasoning(message) && *message.Usage.Reasoning <= *message.Usage.Output {
				// Reasoning tokens that are not replayed back into the next request do not consume the next prompt window.
				used = *message.Usage.Input + (*message.Usage.Output - *message.Usage.Reasoning)
			}
			// A reply that took several requests sums their usage; its
			// window is what the last one occupied.
			if execution := records[i].Metadata.Execution; execution != nil && execution.ContextTokens != nil && *execution.ContextTokens < used {
				used = *execution.ContextTokens
			}
			return used + pendingTokens(records[i+1:])
		}
		// Only the latest completed observation can describe the current context. An
		// incomplete report or summary usage cannot reuse an older total.
		break
	}
	// Retained messages can precede the checkpoint in storage. Their old
	// measurements describe the pre-compaction request, but their content
	// still belongs to the new context alongside the latest summary.
	return pendingTokens(records)
}

func usageReported(usage canonical.Usage) bool {
	return usage.Input != nil || usage.Output != nil || usage.Total != nil ||
		usage.CacheRead != nil || usage.CacheWrite != nil || usage.Reasoning != nil ||
		usage.Cost != nil || usage.Pricing != nil || len(usage.Provider) > 0
}

func completedUsageRecord(record canonical.Record, message *canonical.Message) bool {
	if message.Finish != nil && *message.Finish != canonical.Completed {
		return false
	}
	if runtime := record.Metadata.Runtime; runtime != nil && !runtime.AgentVisible {
		return false
	}
	if execution := record.Metadata.Execution; execution != nil && execution.Observation != nil && len(execution.Observation.Attempts) > 0 {
		last := execution.Observation.Attempts[len(execution.Observation.Attempts)-1]
		if last.Outcome != "" && last.Outcome != protocol.ConversationObservationOutcomeSucceeded {
			return false
		}
	}
	return true
}

func hasSignedReasoning(message *canonical.Message) bool {
	for _, block := range message.Content {
		switch block.Kind {
		case "redacted_thinking":
			return true
		case "thinking":
			if thinking, ok := block.Data.(*canonical.Thinking); ok && thinking.Signature != nil && *thinking.Signature != "" {
				return true
			}
			if thinking, ok := block.Data.(canonical.Thinking); ok && thinking.Signature != nil && *thinking.Signature != "" {
				return true
			}
		}
	}
	return false
}
func pendingTokens(records []canonical.Record) uint64 {
	if len(records) == 0 {
		return 0
	}
	var cache output.Cache
	var count uint64
	for _, record := range cache.Project(handoff.Pending(records)) {
		count += tokens.Chat("", []canonical.Record{record})
	}
	return count
}
func compactionUsage(record canonical.Record) bool {
	return record.Kind == "compaction" || record.Metadata.Execution != nil && record.Metadata.Execution.Purpose != nil && *record.Metadata.Execution.Purpose == canonical.PurposeCompaction
}

// shouldCompact follows the model's window and the compaction policy on every
// route. An agent program's prompt bound limits only a whole-history replay;
// one that exceeds it fails as a context overflow, which compaction recovers.
func shouldCompact(binding model.Binding, state store.AgentState, policy store.CompactionPolicy) bool {
	last := lastMessage(state.Records)
	if last == nil || last.Role == canonical.Assistant {
		return false
	}
	trigger := automaticTrigger(binding, policy)
	return trigger != 0 && contextTokens(state.Records) >= trigger && automaticFailures(binding, state.Records) < pauseAfter
}

// Use the same captured model override, output reserve and percent cap when
// deciding whether the next tool batch can rely on semantic compaction.
func automaticTrigger(binding model.Binding, policy store.CompactionPolicy) uint64 {
	selected := capturedModel(binding)
	budget := store.AgentCompactionBudget(selected, policy)
	if budget == nil || budget.TriggerTokens >= uint64(selected.Context) {
		return 0
	}
	return budget.TriggerTokens
}

// pauseAfter is how many automatic compactions in a row may fail before the
// threshold stops starting one: each costs a summary request and its retries.
const pauseAfter = 3

// automaticFailures counts the automatic compactions that failed in a row for
// this provider and model. A compaction that succeeded, manual or automatic,
// starts the count again, and so does a request another provider or model
// answered. The count is read from the records, so it survives a restart.
func automaticFailures(binding model.Binding, records []canonical.Record) int {
	count := 0
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if record.Kind == "compaction" {
			break
		}
		execution := record.Metadata.Execution
		if execution != nil && execution.Source != nil && execution.Media == nil && (execution.Purpose == nil || *execution.Purpose != canonical.PurposeSearch) &&
			(execution.Source.ID != binding.Provider.ID || execution.Source.Model != binding.Config.Model) {
			break
		}
		if maintenance := record.Metadata.Compaction; maintenance != nil && maintenance.Failure != nil && maintenance.Failure.Source == protocol.ConversationCompactionSourceAutomatic {
			count++
		}
	}
	return count
}

// compactionFailure is the conversation's record of a compaction that failed.
// Clients show it as their own localized notice with the cause.
func (r *Runtime) compactionFailure(x *execution, binding model.Binding, earlier []canonical.Record, manual bool, stage protocol.ConversationCompactionStage, reason protocol.ConversationCompactionReason, attempts []model.Attempt, failure error) canonical.Record {
	detail := protocol.DefaultConversationCompactionFailure()
	detail.Source, detail.Stage, detail.Reason = protocol.ConversationCompactionSourceAutomatic, stage, reason
	if manual {
		detail.Source = protocol.ConversationCompactionSourceManual
	}
	if len(attempts) > 0 {
		detail.Status = attempts[len(attempts)-1].Status
	}
	cause := model.Classify(failure).Message
	detail.Cause = &cause
	record := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant), r.clock.Now())
	record.Provenance.Author = "system"
	runtime := canonical.DefaultRuntime()
	runtime.AgentVisible = false
	record.Metadata.Runtime = &runtime
	// The failure names its provider and model, which the pause counts by. The
	// one that reaches the limit says the pause once.
	scope := model.Scope(binding)
	record.Metadata.Execution = &canonical.Execution{Source: &scope}
	detail.Paused = !manual && automaticFailures(binding, earlier) == pauseAfter-1
	record.Metadata.Compaction = &canonical.Maintenance{Failure: &detail}
	return record
}
func (r *Runtime) compact(x *execution, binding model.Binding, route model.Route, state store.AgentState, manual bool) error {
	return r.compactWith(x, binding, route, state, manual, true, "")
}

func (r *Runtime) compactWithFocus(x *execution, binding model.Binding, route model.Route, state store.AgentState, manual bool, focus string) error {
	return r.compactWith(x, binding, route, state, manual, true, focus)
}

// compactionPlan is what one compaction summarizes and how its checkpoint is
// recorded.
type compactionPlan struct {
	selection          handoff.Selection
	manual, keepRecent bool
	// native allows the route's own compaction to be tried first.
	native                 bool
	preserved              []canonical.Record
	processed, retainMedia bool
	window                 uint32
	// carry is the opaque checkpoint whose readable handoff this compaction
	// writes; the new checkpoint keeps its items for their own route.
	carry *canonical.NativeCompaction
	// focus is an optional voluntary handoff focus supplied by manage_context.
	focus string
}

func (r *Runtime) compactWith(x *execution, binding model.Binding, route model.Route, state store.AgentState, manual, native bool, focus string) error {
	selected := capturedModel(binding)
	// The compacted history reaches the model whole, so its handoff and
	// retained tail are sized for the window a replay can fill.
	window := route.ReplayWindow(selected.Context)
	keepRecent := true
	if last := lastMessage(state.Records); last != nil && last.Error != nil && last.Error.Code != nil && *last.Error.Code == "context_overflow" {
		keepRecent = false
	}
	selection, useful := handoff.Select(state.Records, uint64(window), keepRecent)
	if manual && !useful {
		// An explicit request can summarize a short conversation whose entire
		// history would otherwise fit in the retained tail.
		selection, useful = handoff.Select(state.Records, uint64(window), false)
	}
	if !useful {
		return nil
	}
	var preserved []canonical.Record
	var processedInput, retainMedia bool
	if !manual {
		if latest, _ := latestCompactionInput(selection.Tail); latest < 0 {
			if latest, processed := latestCompactionInput(selection.Prefix); latest >= 0 {
				preserved = append(preserved, selection.Prefix[latest])
				// Inputs joined at one boundary belong together. Even
				// partial output after the batch can precede an overflow.
				// Stop only at an assistant exchange between inputs.
				for {
					previous, answered := latestCompactionInput(selection.Prefix[:latest])
					if previous < 0 || answered {
						break
					}
					preserved = append(preserved, selection.Prefix[previous])
					latest = previous
				}
				slices.Reverse(preserved)
				processedInput = processed
				retainMedia = keepRecent || !processed
			}
		}
	}
	// The route's own compaction needs the history to still fit its window
	// and a route that is not an agent session.
	return r.summarize(x, binding, route, state, compactionPlan{selection: selection, manual: manual, keepRecent: keepRecent, native: native && keepRecent && !route.Session, preserved: preserved, processed: processedInput, retainMedia: retainMedia, window: window, focus: strings.TrimSpace(focus)})
}

// summarize writes the checkpoint for plan: natively where the route can,
// else in place from the prompt cache, else over a rendered transcript.
func (r *Runtime) summarize(x *execution, binding model.Binding, route model.Route, state store.AgentState, plan compactionPlan) error {
	selected := capturedModel(binding)
	selection, manual, keepRecent, window := plan.selection, plan.manual, plan.keepRecent, plan.window
	output := min(model.OutputLimit(binding, true), int64(handoff.Output(uint64(window))))
	cap := handoff.Cap(uint64(window), uint64(output))
	summaryID := protocol.NewRequestID().String()
	hideCompacting := func() {
		if !manual {
			r.feed.Publish(x.inv.Session.ID, protocol.ConversationChange{
				Kind: "hidden",
				Data: protocol.ConversationChangeHiddenPayload{ID: summaryID, Turn: x.inv.Run.Turn},
			})
		}
	}
	if !manual {
		progress, _ := json.Marshal(map[string]any{"type": "compacting", "started_ms": r.clock.Now().UnixMilli()})
		_ = r.feed.Delta(x.inv.Session.ID, protocol.ConversationDraft{ID: summaryID, Turn: x.inv.Run.Turn, Author: "sailry", Parts: []protocol.ConversationPart{{Kind: "resource", Data: json.RawMessage(progress)}}})
	}
	binding, err := r.credential(x.ctx, x.inv, binding)
	if err != nil {
		hideCompacting()
		return err
	}
	sessionBinding := model.Summary(binding)
	summaryBinding := sessionBinding
	if route.Session {
		// A transcript summary runs in an agent session of its own, so it
		// neither replaces nor resumes the session that holds the history.
		summaryBinding.Session = protocol.SessionID{}
	}
	requestText := handoff.Request
	if plan.focus != "" {
		requestText += "\n\nFocus for the handoff:\n" + plan.focus
	} else if manual && strings.TrimSpace(x.inv.Message.Text) != "" {
		requestText += "\n\nUser focus for the handoff:\n" + x.inv.Message.Text
	}
	var attempts compactionAttempts
	// Native, in-place and smaller transcript requests can all serve the
	// same checkpoint. Settle their diagnostics once, like empty replies in
	// inference. Keep the billing and retry records for every attempt.
	requestCtx := x.ctx
	observeRequest := model.RequestObserver(requestCtx)
	var diagnostic model.RequestObservation
	var requestAttempts uint64
	if observeRequest != nil {
		requestCtx = model.WithRequestObserver(requestCtx, func(result model.RequestObservation) { diagnostic = result })
	}
	finishRequest := func(outcome model.RequestOutcome) {
		if observeRequest != nil && diagnostic.Failure != "" && x.ctx.Err() == nil {
			diagnostic.Attempts, diagnostic.Outcome = requestAttempts, outcome
			observeRequest(diagnostic)
		}
	}
	// A compaction that ends without a summary leaves its billed attempts and
	// one record saying where and why it stopped; a stopped turn is no failure.
	failed := func(stage protocol.ConversationCompactionStage, reason protocol.ConversationCompactionReason, failure error) error {
		if f, ok := errors.AsType[*model.Failure](failure); ok && f.RequestObserved() {
			finishRequest(model.RequestFailed)
		}
		hideCompacting()
		var records []canonical.Record
		for _, attempt := range attempts {
			records = append(records, r.observationRecord(x, attempt.binding, canonical.PurposeCompaction, attempt.attempt))
		}
		if x.ctx.Err() == nil {
			records = append(records, r.compactionFailure(x, summaryBinding, state.Records, manual, stage, reason, attempts.requests(), failure))
		}
		if e := r.saveWithProvider(context.WithoutCancel(x.ctx), x.inv.Session.ID, &summaryBinding.Provider, records...); e != nil {
			return e
		}
		return failure
	}
	stream := &summaryStream{}
	// current is the configuration the running attempt uses; its observations
	// record the effort that was actually requested.
	current := summaryBinding
	var lastRetryRequest string
	var visibleRetryStart bool
	observe := func(attempt model.Attempt) error {
		requestAttempts++
		x.timeline.attempt(attempt)
		if attempt.RequestID != lastRetryRequest {
			lastRetryRequest = attempt.RequestID
			visibleRetryStart = false
		}
		// An attempt that waits to be sent again shows as a main request's does.
		if attempt.RetryDelay != nil {
			if attempt.Index == 0 && showFirstRetry(attempt) {
				visibleRetryStart = true
			}
			return r.saveWithProvider(context.WithoutCancel(x.ctx), x.inv.Session.ID, &current.Provider, r.retryRecord(x, current, canonical.PurposeCompaction, attempt, visibleRetryStart))
		}
		stream.usage = attempt.Usage
		attempts = append(attempts, compactionAttempt{attempt: attempt, binding: current})
		return nil
	}
	collect := func(part fantasy.StreamPart) bool { return stream.receive(part) && x.ctx.Err() == nil }
	save := func(summaryBinding model.Binding, rendered string, files []canonical.CompactedFile, native *canonical.NativeCompaction) error {
		finishRequest(model.RequestRecovered)
		return r.saveCompaction(x, state, plan, summaryID, summaryBinding, rendered, files, native, stream.usage, attempts)
	}

	if plan.native {
		current = sessionBinding
		compacted, ok, err := r.nativeCompaction(requestCtx, x, current, route, state, selection, requestText, observe)
		if err != nil {
			return failed(protocol.ConversationCompactionStageRequest, compactionReason(err), err)
		}
		if ok {
			return save(current, compacted.Summary, nil, &compacted.Native)
		}
		current = summaryBinding
	}
	languageModel, err := r.model(x.ctx, summaryBinding)
	if err != nil {
		return failed(protocol.ConversationCompactionStageRequest, protocol.ConversationCompactionReasonRequestFailed, err)
	}
	systemBytes := model.SummarySystemBytes(languageModel, requestText)
	// A summary of a history that still fits reuses the main request when the
	// provider served the latest main request from its prompt cache: the
	// cached prefix then costs a fraction of a fresh transcript. An agent
	// session that holds the history receives only the summary instructions
	// and summarizes everything it holds. Without that evidence, an overflow
	// recovery, or a model that would replay a bounded transcript, the
	// rendered handoff is smaller and cheaper.
	if keepRecent && (route.Session && route.Resident || systemBytes == 0 && servedFromCache(binding, state.Records)) {
		current = sessionBinding
		summary, ok, err := r.inPlaceSummary(requestCtx, x, current, state, selection.Tail, requestText, uint64(selected.Context), uint64(output), cap, observe, collect, stream)
		if err != nil {
			return failed(protocol.ConversationCompactionStageRequest, compactionReason(err), err)
		}
		if ok {
			return r.compactSession(x, current, route, save(current, summary.Render(), compactedFiles(summary), nil))
		}
		stream.reset()
		current = summaryBinding
	}
	if len(selection.Prefix) > 0 {
		if previous := selection.Prefix[0].Checkpoint(); previous != nil && !previous.Readable() {
			// The previous checkpoint is an opaque window only its own route can
			// read. A transcript over it needs its readable handoff first; the
			// attempts this compaction already billed keep their observations.
			var records []canonical.Record
			for _, attempt := range attempts {
				records = append(records, r.observationRecord(x, attempt.binding, canonical.PurposeCompaction, attempt.attempt))
			}
			if err := r.saveWithProvider(context.WithoutCancel(x.ctx), x.inv.Session.ID, &summaryBinding.Provider, records...); err != nil {
				return err
			}
			hideCompacting()
			if _, err := r.readableCheckpoint(x, binding, route, state, true); err != nil {
				return err
			}
			state, err := r.load(x.ctx, x.inv.Session.ID)
			if err != nil {
				return err
			}
			return r.compactWith(x, binding, route, state, manual, false, plan.focus)
		}
	}
	prefix, err := r.projectModelReferences(x.ctx, selection.Prefix)
	if err != nil {
		return failed(protocol.ConversationCompactionStageRequest, compactionReason(err), err)
	}
	system, err := handoff.Prepare(prefix, uint64(window), uint64(output), requestText, systemBytes)
	if err != nil {
		return failed(protocol.ConversationCompactionStageBudget, protocol.ConversationCompactionReasonNoFittingPrefix, err)
	}
	request := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, requestText)), r.clock.Now())
	run := func(system string) error {
		stream.reset()
		call, err := model.BuildCall(summaryBinding, model.Request{System: system, Records: []canonical.Record{request}, MaxOutputTokens: &output, Delegated: x.inv.Session.Delegation != nil})
		if err != nil {
			return err
		}
		return model.Run(r.requestContext(requestCtx, x, summaryBinding), languageModel, call, model.SummaryPurpose, r.clock, observe, collect, nil)
	}
	err = run(system)
	const maxCompactionShrinks = 4
	for shrink := 0; shrink < maxCompactionShrinks && err != nil && x.ctx.Err() == nil && model.Classify(err).Kind == model.ContextOverflow; shrink++ {
		// The model's actual input limit can be much smaller than the captured
		// window. Shrink repeatedly until it fits or reaches the minimum budget.
		smaller, ok := handoff.PrepareSmaller(prefix, uint64(window), uint64(output), requestText, system)
		if !ok || smaller == system {
			break
		}
		system = smaller
		err = run(system)
	}
	if err != nil {
		return failed(protocol.ConversationCompactionStageRequest, compactionReason(err), err)
	}
	if stream.limited {
		return failed(protocol.ConversationCompactionStageSummary, protocol.ConversationCompactionReasonTruncatedSummary, &model.Failure{Kind: model.InvalidResponse, Message: "compaction summary reached its output limit"})
	}
	rawSummary := stream.text.String()
	summary, err := handoff.Parse(rawSummary, cap)
	if err != nil {
		reason := protocol.ConversationCompactionReasonUnexpectedOutput
		message := err.Error()
		if strings.TrimSpace(rawSummary) == "" {
			reason = protocol.ConversationCompactionReasonEmptySummary
		} else {
			if preview := compactionSummaryPreview(rawSummary, 400); preview != "" {
				message += ": " + preview
			}
			logging.Emit(slog.LevelWarn,
				slog.String("area", "agent"),
				slog.String("operation", "compaction_summary"),
				slog.String("phase", logging.Failed),
				slog.String("session", x.inv.Session.ID.String()),
				slog.String("turn", x.inv.Run.Turn.String()),
				slog.String("provider", summaryBinding.Provider.ID.String()),
				slog.String("model", summaryBinding.Config.Model),
				slog.Int("output_bytes", len(rawSummary)),
				slog.String("output_bytes_bucket", compactionSizeBucket(len(rawSummary))),
				slog.String("response_format", string(model.ClassifyResponseFormat([]byte(rawSummary)))),
				slog.Int("output_lines", strings.Count(rawSummary, "\n")+1),
				slog.Bool("has_fence", strings.Contains(rawSummary, "```")),
				slog.Bool("has_brace", strings.Contains(rawSummary, "{")),
				slog.Bool("has_heading", strings.Contains(rawSummary, "## ")),
			)
		}
		return failed(protocol.ConversationCompactionStageSummary, reason, &model.Failure{Kind: model.InvalidResponse, Message: message})
	}
	return r.compactSession(x, sessionBinding, route, save(summaryBinding, summary.Render(), compactedFiles(summary), plan.carry))
}

func compactionSizeBucket(size int) string {
	switch {
	case size <= 0:
		return "empty"
	case size <= 128:
		return "tiny"
	case size <= 1024:
		return "small"
	case size <= 8192:
		return "medium"
	default:
		return "large"
	}
}

func compactionSummaryPreview(raw string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(raw), " ")
	if collapsed == "" || maxRunes <= 0 {
		return ""
	}
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

func compactedFiles(summary handoff.Summary) []canonical.CompactedFile {
	var files []canonical.CompactedFile
	for _, file := range summary.Files {
		description := file.Summary
		if file.KeyCode != nil {
			description += "\n" + *file.KeyCode
		}
		files = append(files, canonical.CompactedFile{Path: file.Path, Summary: &description})
	}
	return files
}

const nativeGatewayCooldown = 5 * time.Minute

// nativeCompaction asks the route to compact the summarized prefix itself.
// ok is false when the route has no native compaction, rejected it or
// returned nothing usable, and Sailry's own handoff should be written
// instead; err ends the compaction as a failure the handoff would meet too.
// The model package remembers a rejection of the feature for the provider
// revision and route. Gateway failures only pause native requests temporarily.
func (r *Runtime) nativeCompaction(requestCtx context.Context, x *execution, binding model.Binding, route model.Route, state store.AgentState, selection handoff.Selection, requestText string, observe func(model.Attempt) error) (model.Compacted, bool, error) {
	// A user's focus for a manual compaction is part of Sailry's handoff
	// request; a provider's summary prompt would replace or drop it.
	if route.Native == "" || requestText != handoff.Request {
		return model.Compacted{}, false, nil
	}
	if model.NativeRejected(binding, route.Native) {
		return model.Compacted{}, false, nil
	}
	// A relay may serve ordinary requests but fail on its compact endpoint.
	// Keep this cooldown separate from credential throttling so the fallback
	// summary and regular turns can proceed immediately.
	key := "native\x00" + binding.Provider.ID.String() + "\x00" + strconv.FormatUint(binding.Provider.Revision, 10) + "\x00" + route.Native
	if _, paused := r.cooldowns.Until(key, r.clock.Now()); paused {
		return model.Compacted{}, false, nil
	}
	languageModel, err := r.model(x.ctx, binding)
	if err != nil {
		return model.Compacted{}, false, err
	}
	// The request is the main request over the records being replaced, so a
	// provider that cached the conversation reads that prefix from its cache.
	included := map[string]bool{}
	for _, record := range selection.Prefix {
		included[record.ID] = true
	}
	prefix := state
	prefix.Records = nil
	for _, record := range state.Records {
		if included[record.ID] {
			prefix.Records = append(prefix.Records, record)
		}
	}
	request, err := r.mainRequest(x, binding, prefix, prompt.Instruction(x.inv.Session.Delegation != nil, r.systemPrompt), false)
	if err != nil {
		return model.Compacted{}, false, err
	}
	call, err := model.BuildVisibleProjectedCall(binding, request)
	if err != nil {
		return model.Compacted{}, false, err
	}
	compacted, err := model.CompactNative(r.requestContext(requestCtx, x, binding), languageModel, binding, call, r.clock, observe)
	switch {
	case err == nil:
		nativeOutcome(binding, route, "native", nil)
		return compacted, true, nil
	case errors.Is(err, model.ErrNativeUnsupported):
		nativeOutcome(binding, route, "unsupported", err)
		return model.Compacted{}, false, nil
	case errors.Is(err, model.ErrNativeUnusable):
		nativeOutcome(binding, route, "unusable", err)
		return model.Compacted{}, false, nil
	}
	// Limits, balances and credentials stop the summary that would replace
	// this request as well; a provider error or outage does not.
	if compactionStops(x, err) {
		return model.Compacted{}, false, err
	}
	if model.Classify(err).Kind == model.Unavailable {
		now := r.clock.Now()
		r.cooldowns.Observe(key, now.Add(nativeGatewayCooldown), now)
	}
	nativeOutcome(binding, route, "failed", err)
	return model.Compacted{}, false, nil
}

// compactionStops reports a failed summary request whose cause would stop
// the summary that replaces it too: cancellation, rate limits, balances,
// credentials, or retries that were already spent.
func compactionStops(x *execution, err error) bool {
	failure := model.Classify(err)
	switch kind := failure.Kind; {
	case x.ctx.Err() != nil, failure.Exhausted, failure.WaitExhausted, kind == model.Cancelled, kind == model.RateLimited, kind == model.Quota, kind == model.Authentication, kind == model.NotConfigured:
		return true
	}
	return false
}

// nativeOutcome records whether a route compacted natively or fell back to
// Sailry's handoff, the only place that choice is observable after the fact.
func nativeOutcome(binding model.Binding, route model.Route, outcome string, err error) {
	attrs := []slog.Attr{slog.String("area", "agent"), slog.String("operation", "native_compaction"), slog.String("execution_outcome", outcome),
		slog.String("provider", binding.Provider.ID.String()), slog.String("request_mode", route.Native), slog.String("model", binding.Config.Model)}
	level := slog.LevelInfo
	if err != nil {
		level = slog.LevelWarn
		attrs = append(attrs, slog.String("reason", string(model.Classify(err).Kind)))
	}
	logging.Emit(level, attrs...)
}

// readableCheckpoint writes Sailry's readable handoff for the latest
// checkpoint when it is an opaque window and the history is next read by
// another route, or by Sailry itself when force is set. The new checkpoint
// has the same boundary and keeps the window for its own route. written is
// false when nothing needed it.
func (r *Runtime) readableCheckpoint(x *execution, binding model.Binding, route model.Route, state store.AgentState, force bool) (bool, error) {
	latest := -1
	for i, record := range state.Records {
		if record.Kind == "compaction" {
			latest = i
		}
	}
	if latest < 0 {
		return false, nil
	}
	checkpoint := state.Records[latest].Checkpoint()
	if checkpoint == nil || checkpoint.Native == nil || checkpoint.Readable() || !force && model.ReplaysNative(binding, state.Records[latest]) {
		return false, nil
	}
	// Without the opaque checkpoints, the history is what those checkpoints
	// replaced: the latest readable handoff and everything after it.
	records := slices.DeleteFunc(slices.Clone(state.Records), func(record canonical.Record) bool {
		value := record.Checkpoint()
		return value != nil && !value.Readable()
	})
	var previous *canonical.Record
	for i := range records {
		if records[i].Kind == "compaction" {
			previous = &records[i]
		}
	}
	visible := handoff.Visible(records)
	cut := slices.IndexFunc(visible, func(record canonical.Record) bool { return record.ID == checkpoint.Boundary })
	boundary := slices.IndexFunc(records, func(record canonical.Record) bool { return record.ID == checkpoint.Boundary })
	if cut < 0 || boundary < 0 {
		return false, &model.Failure{Kind: model.InvalidRequest, Message: "compacted history has no readable boundary"}
	}
	selection := handoff.Selection{Prefix: slices.Clone(visible[:cut+1]), Tail: slices.Clone(visible[cut+1:]), Boundary: records[boundary]}
	if previous != nil && selection.Prefix[0].ID == previous.ID {
		if message := selection.Prefix[0].Message(); message != nil {
			summary := *previous.Checkpoint()
			summary.Summary = *message
			selection.Prefix[0].Kind, selection.Prefix[0].Data = "compaction", &summary
		}
	}
	window := route.ReplayWindow(capturedModel(binding).Context)
	return true, r.summarize(x, binding, route, state, compactionPlan{selection: selection, window: window, carry: checkpoint.Native})
}

// compactSession follows a saved handoff on an agent session that holds the
// history and advertises `/compact`: the agent shrinks its own context and
// keeps serving the session, as in T3 Code, instead of a new session that
// replays the handoff. The handoff came first, while the session still held
// everything; the command is a second pass over that context. A command that
// fails leaves the recorded handoff, and the next request replays it.
func (r *Runtime) compactSession(x *execution, binding model.Binding, route model.Route, saved error) error {
	if saved != nil || !route.Session || !route.Resident || !route.Compact {
		return saved
	}
	state, err := r.load(x.ctx, x.inv.Session.ID)
	if err != nil {
		return err
	}
	request, err := r.mainRequest(x, binding, state, prompt.Instruction(x.inv.Session.Delegation != nil, r.systemPrompt), false)
	if err != nil {
		return err
	}
	call, err := model.BuildVisibleProjectedCall(binding, request)
	if err != nil {
		return err
	}
	languageModel, err := r.model(x.ctx, binding)
	if err != nil {
		return err
	}
	_ = model.CompactSession(x.ctx, languageModel, call)
	return x.ctx.Err()
}

// servedFromCache reports whether the latest main request of this provider
// and model read part of its input from the provider's prompt cache.
func servedFromCache(binding model.Binding, records []canonical.Record) bool {
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		message := record.Message()
		if message == nil || message.Role != canonical.Assistant || message.Usage == nil || !usageReported(*message.Usage) || compactionUsage(record) {
			continue
		}
		if !completedUsageRecord(record, message) {
			continue
		}
		execution := record.Metadata.Execution
		if execution == nil || execution.Source == nil || execution.Purpose == nil || *execution.Purpose != canonical.PurposeMain {
			continue
		}
		if execution.Source.ID != binding.Provider.ID || execution.Source.Model != binding.Config.Model {
			return false
		}
		return message.Usage.CacheRead != nil && *message.Usage.CacheRead > 0
	}
	return false
}

// compactionAttempt is one billed summary request and the configuration it
// ran with.
type compactionAttempt struct {
	attempt model.Attempt
	binding model.Binding
}
type compactionAttempts []compactionAttempt

func (a compactionAttempts) requests() []model.Attempt {
	out := make([]model.Attempt, len(a))
	for i, value := range a {
		out[i] = value.attempt
	}
	return out
}

// summaryStream collects one summary attempt's text and how it ended.
type summaryStream struct {
	text                           strings.Builder
	limited, textBlock, toolCalled bool
	usage                          canonical.Usage
}

func (s *summaryStream) reset() {
	s.text.Reset()
	s.limited, s.textBlock, s.toolCalled = false, false, false
}
func (s *summaryStream) receive(part fantasy.StreamPart) bool {
	switch part.Type {
	case fantasy.StreamPartTypeTextDelta:
		if !s.textBlock && s.text.Len() > 0 {
			s.text.WriteByte('\n')
		}
		s.text.WriteString(part.Delta)
		s.textBlock = true
	case fantasy.StreamPartTypeToolCall:
		s.toolCalled = true
		s.textBlock = false
	case fantasy.StreamPartTypeReasoningDelta, fantasy.StreamPartTypeReasoningEnd:
		s.textBlock = false
	case fantasy.StreamPartTypeFinish:
		switch strings.ToLower(string(part.FinishReason)) {
		case "length", "max_tokens", "max_output_tokens":
			s.limited = true
		}
	}
	return true
}

func compactionReason(err error) protocol.ConversationCompactionReason {
	switch model.Classify(err).Kind {
	case model.RateLimited, model.Quota:
		return protocol.ConversationCompactionReasonRateLimited
	case model.Authentication, model.NotConfigured:
		return protocol.ConversationCompactionReasonAuthorizationFailed
	case model.ContextOverflow:
		return protocol.ConversationCompactionReasonContextOverflow
	case model.InvalidRequest, model.Unsupported:
		return protocol.ConversationCompactionReasonServiceRejected
	case model.InvalidResponse:
		return protocol.ConversationCompactionReasonIncompleteResponse
	}
	return protocol.ConversationCompactionReasonRequestFailed
}

// inPlaceSummary appends instructions to the main prompt, tools and history.
// The lower summary effort may invalidate a provider's cached prefix. A false
// result without an error falls back to a rendered transcript.
func (r *Runtime) inPlaceSummary(requestCtx context.Context, x *execution, binding model.Binding, state store.AgentState, tail []canonical.Record, requestText string, contextLimit, outputLimit, cap uint64, observe func(model.Attempt) error, collect func(fantasy.StreamPart) bool, stream *summaryStream) (handoff.Summary, bool, error) {
	instructions := handoff.InPlace(contextLimit, outputLimit, tail)
	if requestText != handoff.Request {
		instructions += strings.TrimPrefix(requestText, handoff.Request)
	}
	// The handoff needs its summary output plus room for summary reasoning,
	// not the main step's whole output limit: automatic compaction starts once
	// history leaves less than that limit free. A thinking budget must stay
	// below the output limit, so a budget effort keeps the main limit, as does
	// a request whose cached thinking parameters follow its limit.
	maxOutput := model.InPlaceOutputLimit(binding, int64(2*outputLimit))
	if main := model.OutputLimit(binding, false); main > 0 && binding.Config.Effort.Kind == "budget" {
		maxOutput = main
	}
	if contextTokens(state.Records)+handoff.InPlaceTokens(instructions)+uint64(maxOutput) > contextLimit {
		return handoff.Summary{}, false, nil
	}
	request, err := r.mainRequest(x, binding, state, prompt.Instruction(x.inv.Session.Delegation != nil, r.systemPrompt), false)
	if err != nil {
		return handoff.Summary{}, false, err
	}
	request.MaxOutputTokens = &maxOutput
	ask := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, instructions)), r.clock.Now())
	request.Records = append(request.Records, ask)
	call, err := model.BuildVisibleProjectedCall(binding, request)
	if err != nil {
		return handoff.Summary{}, false, err
	}
	languageModel, err := r.model(x.ctx, binding)
	if err != nil {
		return handoff.Summary{}, false, err
	}
	stream.reset()
	err = model.Run(r.requestContext(requestCtx, x, binding), languageModel, call, model.SummaryPurpose, r.clock, observe, collect, nil)
	if err != nil {
		// A request that spent its retries would spend them again on the transcript.
		if compactionStops(x, err) {
			return handoff.Summary{}, false, err
		}
		return handoff.Summary{}, false, nil
	}
	if stream.toolCalled || stream.limited {
		return handoff.Summary{}, false, nil
	}
	summary, err := handoff.Parse(stream.text.String(), cap)
	if err != nil {
		return handoff.Summary{}, false, nil
	}
	return summary, true, nil
}

// saveCompaction records a handoff as the conversation's checkpoint. rendered
// is empty for an opaque native window, which has no readable text yet.
func (r *Runtime) saveCompaction(x *execution, state store.AgentState, plan compactionPlan, summaryID string, summaryBinding model.Binding, rendered string, files []canonical.CompactedFile, native *canonical.NativeCompaction, usage canonical.Usage, attempts compactionAttempts) error {
	selection, manual, preserved, retainMedia := plan.selection, plan.manual, plan.preserved, plan.retainMedia
	boundary := selection.Boundary
	message := canonical.NewMessage(canonical.User)
	if strings.TrimSpace(rendered) != "" {
		message = canonical.NewMessage(canonical.User, canonical.Text(0, rendered))
	}
	message.Model = &summaryBinding.Config.Model
	message.Usage = &usage
	// The last summary attempt is billed on the summary; earlier attempts retain
	// their independent observations.
	compacted := canonical.Compaction{Boundary: boundary.ID, Summary: message, Start: state.Records[0].Created, End: boundary.Created, Files: files, Native: native}
	record := canonical.NewRecord(x.inv.Run.Turn, "compaction", &compacted, r.clock.Now())
	record.ID = summaryID
	record.Provenance.Author = "system"
	runtime := canonical.DefaultRuntime()
	runtime.UserVisible = false
	record.Metadata.Runtime = &runtime
	tailState := state
	tailState.Records = selection.Tail
	loaded := retainedTools(tailState)
	record.Metadata.Context = &canonical.Context{LoadedTools: &loaded}
	var records []canonical.Record
	if len(attempts) > 0 {
		for _, attempt := range attempts[:len(attempts)-1] {
			records = append(records, r.observationRecord(x, attempt.binding, canonical.PurposeCompaction, attempt.attempt))
		}
		final := attempts[len(attempts)-1]
		last := r.observationRecord(x, final.binding, canonical.PurposeCompaction, final.attempt)
		record.Metadata.Execution = last.Metadata.Execution
	}
	records = append(records, record)
	if len(selection.Tail) == 0 {
		continuation := "Context was compacted. The preceding summary covers the earlier conversation. Do not mention the summary or compaction. Continue calling tools as necessary to complete the task."
		if plan.processed {
			continuation += " The following messages restate the task already in progress. Resume from the recorded progress without repeating completed steps or earlier replies."
		} else if len(preserved) > 0 {
			continuation += " The following user messages are in chronological order. Address the latest question or correction first, even if the summary suggests a different next step."
		}
		if manual {
			continuation = "Context was compacted at the user's request. The preceding summary covers the earlier conversation. Do not mention the summary or compaction. Continue from the summarized context."
		}
		continuation = "<runtime-continuation>" + continuation + "</runtime-continuation>"
		continued := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, continuation)), r.clock.Now())
		continued.Provenance.Author = "assistant"
		notice := runtime
		notice.TurnContext = true
		continued.Metadata.Runtime = &notice
		records = append(records, continued)
	}
	for _, input := range preserved {
		var blocks []canonical.Block
		message, _, err := input.ModelContent()
		if err != nil {
			return err
		}
		if message == nil {
			continue
		}
		for _, block := range message.Content {
			switch block.Kind {
			case "text":
			case "image", "document", "file":
				if !retainMedia {
					continue
				}
			default:
				continue
			}
			block.Index = uint64(len(blocks))
			blocks = append(blocks, block)
		}
		if len(blocks) > 0 {
			// A split can cover the current user input. Keep its exact content
			// and original attachment binding alongside the retained exchanges.
			carry := canonical.NewRecord(input.Turn, "message", canonical.NewMessage(canonical.User, blocks...), r.clock.Now())
			carry.Provenance.Author = "assistant"
			placement := runtime
			if len(selection.Tail) != 0 {
				placement.CompactionInputAfter = boundary.ID
			}
			carry.Metadata.Runtime = &placement
			records = append(records, carry)
		}
	}
	return r.saveWithProvider(x.ctx, x.inv.Session.ID, &summaryBinding.Provider, records...)
}

func latestCompactionInput(records []canonical.Record) (index int, processed bool) {
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if record.Kind != "message" || compactionUsage(record) || record.Metadata.Runtime != nil && record.Metadata.Runtime.TurnContext {
			continue
		}
		if input := record.Metadata.Input; input != nil && input.Source != nil && *input.Source == canonical.InputNotice {
			continue
		}
		message, _, err := record.ModelContent()
		if err != nil || message == nil {
			continue
		}
		if message.Role == canonical.Assistant && message.Error == nil {
			processed = true
		}
		if message.Role != canonical.User || containsTool(message) {
			continue
		}
		for _, block := range message.Content {
			switch block.Kind {
			case "text", "image", "document", "file":
				return i, processed
			}
		}
	}
	return -1, processed
}

func containsTool(message *canonical.Message) bool {
	for _, block := range message.Content {
		if block.Kind == "tool_request" || block.Kind == "tool_response" {
			return true
		}
	}
	return false
}
func retainedTools(state store.AgentState) []string {
	present := map[string]bool{}
	searches := map[string]bool{}
	for _, record := range handoff.Visible(state.Records) {
		if m := record.Message(); m != nil {
			for _, block := range m.Content {
				switch value := block.Data.(type) {
				case *canonical.ToolRequest:
					if value.Error == nil {
						present[value.Name] = true
						if value.Name == "tool_search" {
							searches[value.ID] = true
						}
					}
				case *canonical.ToolResponse:
					if value.Format == canonical.MCPError || !searches[value.ID] {
						continue
					}
					var discovered struct {
						Tools      []struct{ Name string } `json:"tools"`
						Structured json.RawMessage         `json:"structuredContent"`
					}
					if json.Unmarshal(value.Result.Value, &discovered) != nil {
						continue
					}
					if value.Format == canonical.MCP && len(discovered.Structured) > 0 {
						_ = json.Unmarshal(discovered.Structured, &discovered)
					}
					for _, tool := range discovered.Tools {
						present[tool.Name] = true
					}
				}
			}
		}
	}
	out := []string{}
	for _, name := range state.LoadedTools {
		if present[name] {
			out = append(out, name)
		}
	}
	return out
}
