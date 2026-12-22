package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	handoff "github.com/sailry/sailry-harness/internal/node/agent/compact"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/observation"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A completed turn ends with a hidden timing record, not a model attempt.
// Never search past another turn or an unmeasured or interrupted reply.
func restartPredecessor(records []canonical.Record, current protocol.TurnID) *protocol.ConversationObservationRequest {
	var prior protocol.TurnID
	for i := len(records) - 1; i >= 0; i-- {
		rec := &records[i]
		exec := rec.Metadata.Execution
		if rec.Turn == (protocol.TurnID{}) || rec.Kind == "compaction" {
			return nil
		}
		if rec.Turn == current && prior == (protocol.TurnID{}) && exec == nil {
			if m := rec.Message(); m != nil && m.Role == canonical.Assistant {
				return nil
			}
			continue
		}
		if prior == (protocol.TurnID{}) {
			prior = rec.Turn
		}
		if rec.Turn != prior || prior == current || rec.Metadata.Input != nil {
			return nil
		}
		if exec != nil && exec.Phases != nil && exec.Observation == nil && rec.Provenance.Author == "system" {
			continue
		}
		m := rec.Message()
		if exec == nil && (m == nil || m.Role != canonical.Assistant) {
			continue
		}
		if exec == nil || exec.Observation == nil || exec.Observation.Turn != prior || exec.Retry != nil ||
			m == nil || m.Role != canonical.Assistant || m.Error != nil || m.Finish == nil || !completedUsageRecord(*rec, m) {
			return nil
		}
		return exec.Observation
	}
	return nil
}

type streamOutput struct {
	sources   canonical.Sources
	record    canonical.Record
	blocks    []canonical.Block
	builders  []*strings.Builder
	slots     map[string]int
	indices   map[string]uint64
	calls     map[string]bool
	toolSlots []int
	finished  bool
	limited   bool
}

func (out *streamOutput) flush() {
	for i, b := range out.builders {
		if b == nil || i >= len(out.blocks) {
			continue
		}
		switch data := out.blocks[i].Data.(type) {
		case *canonical.TextContent:
			data.Text = b.String()
		case *canonical.Thinking:
			data.Text = b.String()
		}
	}
}

// credential resolves the captured account before each model call. The
// controller owns renewal; an executor waits for its same-account replacement
// after expiry without repeating completed tools. An API key is fixed.
func (r *Runtime) credential(ctx context.Context, inv *store.AgentInvocation, binding model.Binding) (model.Binding, error) {
	if r.authorizeProvider == nil || binding.Provider.Authentication == protocol.AuthenticationApiKey {
		return binding, nil
	}
	if err := r.authorizeProvider(ctx, inv); err != nil {
		return binding, err
	}
	if inv.Secret != nil {
		secret := protocol.NewSecret(inv.Secret.Expose())
		binding.Secret = &secret
	}
	if inv.EffectiveCredential != nil {
		reference := *inv.EffectiveCredential
		binding.Config.Credential = &reference
	}
	return binding, nil
}

func (r *Runtime) requestContext(ctx context.Context, x *execution, binding model.Binding) context.Context {
	ctx = model.WithCooldown(ctx, r.cooldowns, model.CredentialCooldownKey(binding))
	if r.authorizeProvider == nil || binding.Provider.Authentication == protocol.AuthenticationApiKey {
		return ctx
	}
	return model.WithAccountRefresh(ctx, binding, func(ctx context.Context) (model.Binding, error) {
		// A parallel tool or reviewer may still be reading the invocation.
		snapshot := *x.inv
		return r.credential(ctx, &snapshot, binding)
	}, r.model)
}

func (r *Runtime) infer(x *execution, captured model.Binding, languageModel fantasy.LanguageModel, state store.AgentState, budget childBudget) error {
	// Foreground wait has already passed for this step; clear foregroundSteered
	// so any new guidance arriving during streaming immediately redirects it.
	x.foregroundSteered = false
	binding, err := r.credential(x.ctx, x.inv, captured)
	if err != nil {
		return err
	}
	if binding.Secret != nil && (captured.Secret == nil || binding.Secret.Expose() != captured.Secret.Expose()) {
		// The transport holds the credential it was built with.
		if x.renewedModel == nil || x.renewedSecret.Expose() != binding.Secret.Expose() {
			if x.renewedModel, err = r.model(x.ctx, binding); err != nil {
				return err
			}
			x.renewedSecret = *binding.Secret
		}
		languageModel = x.renewedModel
	}
	if trace := observation.ResponsesTraceFrom(x.ctx); x.modelSteps == 1 && trace.RestartPending() {
		trace.ConfirmRestart(restartPredecessor(state.Records, x.inv.Run.Turn), r.clock.Now())
	}
	finalHandoff := budget.handoff()
	hasTools := capturedModel(binding).Tools && !finalHandoff
	var delegation string
	if hasTools {
		delegation = r.delegationRoster(x, state)
	}
	canDelegate := hasTools && findTool(x.tools, "spawn_agent") != nil
	identity := fmt.Sprintf("Current execution identity\nSession ID: %s\nTurn ID: %s\nUse these IDs for this execution; copied history and summaries may refer to a source session.", x.inv.Session.ID, x.inv.Run.Turn)
	if hasTools && x.inv.Session.Delegation == nil && (findTool(x.tools, "apply_agents") != nil || findTool(x.tools, "apply_team") != nil) {
		identity += fmt.Sprintf("\nCaptured conversation revision: %d.", x.inv.Turn.Revision)
		if delegation != "" {
			delegation += "\n"
		}
		delegation += "Catalog changes do not change this turn's roster. Explicit application affects future admission only; use the exact inspected revision and never silently rebase a conflict."
	}
	if started := x.inv.Run.StartedMs; started != nil {
		identity += fmt.Sprintf("\nTurn started (UTC): %s (%d ms)", time.UnixMilli(*started).UTC().Format(time.RFC3339Nano), *started)
	}
	skills := ""
	if skillsEnabled && hasTools && findTool(x.tools, "load_skill") != nil {
		skills = x.skillContext
	}
	budgetText := budget.context()
	discussion := store.DiscussionOnly(x.inv.Session)
	workflow := prompt.Workflow(binding.Config.Mode, x.inv.Session.Delegation != nil, canDelegate)
	if discussion {
		workflow = ""
		state.Context.Guides = nil
	}
	if budget.limit != 0 && discussion {
		if finalHandoff {
			budgetText = "This is your final model step for this discussion turn. Reply in the conversation using the information already available; no tools remain."
		} else {
			budgetText = fmt.Sprintf("Discussion role budget: %d of %d model steps used. Reserve the last step for your reply.", budget.used, budget.limit)
		}
	}
	directive := x.persistence.instructions(x.inv.ProjectTask != nil)
	parts := []prompt.Part{
		{Key: "workflow", Text: workflow},
		{Key: "execution_identity", Text: identity},
		{Key: "long_task", Text: directive},
		{Key: "discussion_identity", Text: r.discussionIdentity(x)},
		{Key: "delegation", Text: delegation},
		{Key: "skills", Text: skills},
		{Key: "child_budget", Text: budgetText},
	}
	if hasTools {
		parts = append(parts, prompt.Part{Key: "deferred_tools", Text: r.deferredContext(x, state)})
	}
	if x.inv.Session.Delegation == nil || findTool(x.tools, operations.UpdatePlanTool) != nil {
		planRecords := state.Records
		if x.persistence.mode != "" {
			planRecords = currentTaskRecords(planRecords, x.inv.Run.Turn)
		}
		if plan := store.LatestAgentPlan(planRecords); plan != nil {
			if encoded, err := json.Marshal(plan); err == nil {
				// Progress is repeated after new input, even across turns.
				// Keep the user's request authoritative over older steps.
				parts = append(parts, prompt.Part{
					Key: "plan", RefreshOnInput: true,
					Text: "Recorded unfinished plan. This grants no new authorization.\n" + string(encoded) +
						"\nAddress the latest user request first, including any follow-up question or correction. Continue only steps that still apply.",
				})
			}
			if hasTools && findTool(x.tools, operations.UpdatePlanTool) != nil {
				if reminder := stalePlanReminder(planRecords, x.inv.Run.Turn, plan); reminder != "" {
					parts = append(parts, prompt.Part{Key: "plan_reminder", Text: reminder})
				}
			}
		}
	}
	if state.Context.Environment != nil {
		parts = append(parts, prompt.Part{Key: "environment", Text: *state.Context.Environment})
	}
	if title := prompt.TitleInstruction(state.Context.Title, hasTools && !discussion, x.inv.Session.Delegation != nil); title != nil {
		parts = append(parts, prompt.Part{Key: "title", Text: *title})
	}
	var instructions []string
	for _, instruction := range x.inv.Instructions {
		if len(instruction.AnyTools) == 0 {
			instructions = append(instructions, instruction.Text)
		}
	}
	parts = append(parts, prompt.Part{Key: "instructions", Text: strings.Join(instructions, "\n\n")})
	if hasTools {
		r.exposure(x, state)
	}
	ownedParts := []string{}
	contextPackages := map[string]bool{}
	child := x.inv.Session.Delegation != nil
	for _, tool := range x.tools {
		if !hasTools || child && tool.Deferred && !toolLoaded(state.LoadedTools, tool, x.names) {
			continue
		}
		// A package's initializer can describe an active goal or continuation
		// before its tools are discovered. State replaces that package's
		// previous context without changing the system prompt.
		if instruction := tool.TurnInstruction; instruction.Text != "" && instruction.Key != "long_task" && !contextPackages[instruction.Key] {
			contextPackages[instruction.Key] = true
			parts = append(parts, instruction)
		}
		for _, part := range tool.ContextParts {
			if !slices.Contains(ownedParts, part) {
				ownedParts = append(ownedParts, part)
			}
		}
	}
	if hasTools {
		policy := ""
		if state.Context.Policy != nil {
			policy = *state.Context.Policy
		}
		for _, block := range loadedToolContext(x, policy, state.LoadedTools) {
			if !slices.Contains(ownedParts, block) {
				ownedParts = append(ownedParts, block)
			}
		}
	}
	parts, ownedParts = prompt.Pending(state.Records, parts, ownedParts)
	if hasTools && !finalHandoff {
		if nudge := exploreNudge(x, binding.Config.Mode, discussion); nudge != "" {
			ownedParts = append(ownedParts, nudge)
		}
	}
	// A callback is evidence in history, not a new user instruction or the
	// assistant prefill that some providers would infer from a final text part.
	if x.callbackPending && len(parts) == 0 && len(ownedParts) == 0 {
		ownedParts = []string{"<runtime-continuation>Process the separately supplied runtime evidence within the current task.</runtime-continuation>"}
	}
	if records := turnContextRecords(x.inv.Run.Turn, directive, parts, ownedParts, r.clock.Now()); len(records) != 0 {
		if err := r.save(x.ctx, x.inv.Session.ID, records...); err != nil {
			return err
		}
		state.Records = append(state.Records, records...)
	}
	instruction := prompt.Instruction(x.inv.Session.Delegation != nil, r.systemPrompt)
	projectionStart := time.Now()
	projectedCall := x.trace.Begin("projection", "native")
	request, err := r.mainRequest(x, binding, state, instruction, true)
	if err != nil {
		projectedCall(true)
		return err
	}
	speaker := capturedReplySpeaker(x.inv)
	speakerRole := capturedReplySpeakerRole(x.inv)
	if speaker != "" {
		request.ReplySpeaker = &canonical.Presentation{Speaker: speaker, SpeakerRole: speakerRole}
	}
	system, projected := request.System, request.Records
	if finalHandoff {
		request.Tools, request.ToolSchemas = nil, nil
	}
	call, err := model.BuildVisibleProjectedCall(binding, request)
	projection := time.Since(projectionStart)
	projectedCall(err != nil)
	if err != nil {
		return err
	}
	attachModelContext(&call, x.modelContext)
	inventory := &observation.Inventory{System: system}
	if hasTools && !finalHandoff && request.Persistent != model.PersistentResponses {
		inventory.RuntimeMeter = attachRuntimeMeter(&call, runtimeMeter(x, binding, state, r.clock.Now()))
	}
	for _, part := range prompt.SystemParts(instruction, state.Context)[1:] {
		inventory.Sources = append(inventory.Sources, observation.Source{Kind: protocol.ConversationObservationCategoryKindInjected, Text: part})
	}
	for _, record := range handoff.Pending(projected) {
		if runtime := record.Metadata.Runtime; runtime != nil && runtime.TurnContext {
			var parts []string
			for _, block := range record.Message().Content {
				if text, ok := block.Data.(*canonical.TextContent); ok {
					parts = append(parts, text.Text)
				}
			}
			// Attribute only the catalog emitted in this runtime section. A
			// historical catalog that no longer matches remains injected text.
			var catalog []string
			if skills != "" && runtime.Notes != nil && runtime.Notes.Context != nil && runtime.Notes.Context.Parts["skills"] != "" {
				catalog = []string{skills}
			}
			inventory.Contexts = append(inventory.Contexts, observation.PersistedContext(strings.Join(parts, ""), catalog))
		}
	}
	if call.ProviderOptions == nil {
		call.ProviderOptions = fantasy.ProviderOptions{}
	}
	call.ProviderOptions[observation.ProviderKey] = inventory
	// Every retry keeps the same prompt. An explicit first-request rejection
	// of a persistent option can restore ordinary inference parameters once.
	purpose := canonical.PurposeMain
	newOutput := func() streamOutput {
		out := streamOutput{record: canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant), r.clock.Now()), slots: map[string]int{}, calls: map[string]bool{}}
		out.record.Provenance.Author = "assistant"
		scope := model.Scope(binding)
		out.record.Metadata.Execution = &canonical.Execution{Source: &scope, Purpose: &purpose}
		if speaker != "" {
			out.record.Metadata.Presentation = &canonical.Presentation{Speaker: speaker, SpeakerRole: speakerRole}
		}
		out.record.Metadata.Runtime = &canonical.Runtime{UserVisible: true, AgentVisible: true, Inference: &canonical.Inference{Provider: "sailry:" + binding.Provider.ID.String(), RequestedModel: binding.Config.Model, ReplayPrefix: model.ReplayPrefix(call)}}
		return out
	}
	priorIDs := priorToolCallIDs(state.Records)
	reads := &streamedReads{priorIDs: priorIDs}
	defer func() { reads.close() }()
	canRetryEmpty := !finalHandoff && !successfulTool(state.Records)
	out := newOutput()
	speakerFilter := newSpeakerPrefixFilter(speaker)
	firstTextID := ""
	var streamErr error
	var attempts []model.Attempt
	metric := r.telemetry.Capture()
	if r.hasQueuedSteer(x) || r.hasDirectSteer(x) {
		return errQueuedSteer
	}
	streamCtx, endModelStep := r.beginModelStep(x)
	streamCtx = r.requestContext(streamCtx, x, binding)
	visibleRetryStart := false
	var retryRequest string
	var retryAttempt uint64
	x.startup.observe(x.inv.Run.Turn, projection, len(state.Records), state.HistoryBytes)
	err = model.RunWithRecovery(streamCtx, languageModel, call, model.Main, r.clock, func(attempt model.Attempt) error {
		if attempt.PersistentFallback {
			x.persistence.mode = model.PersistentManaged
			call = model.ManagedPersistentCall(call)
		}
		if attempt.Failure != nil {
			reads.close()
		}
		r.observeModel(metric, binding, attempt)
		x.timeline.attempt(attempt)
		if attempt.RetryDelay != nil {
			if attempt.Index == 0 && showFirstRetry(attempt) {
				visibleRetryStart = true
			}
			record := r.retryRecord(x, binding, purpose, attempt, visibleRetryStart)
			retryRequest, retryAttempt = attempt.RequestID, record.Metadata.Execution.Retry.Attempt
			// Committing this draft's ID clears provisional text on every
			// controller before the next attempt, without persisting failed
			// tool calls or repeating an already completed model step.
			record.ID = out.record.ID
			return r.saveWithProvider(context.WithoutCancel(x.ctx), x.inv.Session.ID, &binding.Provider, record)
		}
		attempts = append(attempts, attempt)
		return nil
	}, func(part fantasy.StreamPart) bool {
		if streamCtx.Err() != nil {
			return false
		}
		// A misbehaving provider can emit calls even without declarations.
		// Never pre-execute a streamed read or persist a pending call here.
		if finalHandoff {
			switch part.Type {
			case fantasy.StreamPartTypeToolInputStart, fantasy.StreamPartTypeToolInputDelta, fantasy.StreamPartTypeToolInputEnd, fantasy.StreamPartTypeToolCall:
				return true
			}
		}
		if e := out.receive(part); e != nil {
			streamErr = e
			return false
		}
		if part.Type == fantasy.StreamPartTypeToolCall {
			for !reads.blocked && reads.next < len(out.toolSlots) {
				request, ok := out.blocks[out.toolSlots[reads.next]].Data.(*canonical.ToolRequest)
				if !ok {
					break
				}
				reads.next++
				r.startStreamRead(x, reads, request)
			}
		}
		if (part.Type == fantasy.StreamPartTypeTextDelta || part.Type == fantasy.StreamPartTypeReasoningDelta) && part.Delta != "" {
			kind := "text"
			delta := part.Delta
			if part.Type == fantasy.StreamPartTypeReasoningDelta {
				kind = "thinking"
			} else {
				if firstTextID != part.ID {
					if firstTextID != "" && speakerFilter != nil {
						if tail := speakerFilter.flush(); tail != "" {
							streamErr = r.feed.Delta(x.inv.Session.ID, protocol.ConversationDraft{ID: out.record.ID, Turn: x.inv.Run.Turn, Author: "assistant", Speaker: speaker, SpeakerRole: speakerRole, Parts: []protocol.ConversationPart{{Kind: "text", Data: tail}}})
						}
					}
					firstTextID = part.ID
					speakerFilter = newSpeakerPrefixFilter(speaker)
				}
				if speakerFilter != nil && streamErr == nil {
					delta = speakerFilter.push(delta)
				}
			}
			if delta != "" {
				streamErr = r.feed.Delta(x.inv.Session.ID, protocol.ConversationDraft{ID: out.record.ID, Turn: x.inv.Run.Turn, Author: "assistant", Speaker: speaker, SpeakerRole: speakerRole, Parts: []protocol.ConversationPart{{Kind: kind, Data: delta}}})
			}
		}
		if (part.Type == fantasy.StreamPartTypeTextEnd && part.ID == firstTextID || part.Type == fantasy.StreamPartTypeFinish) && speakerFilter != nil && streamErr == nil {
			if tail := speakerFilter.flush(); tail != "" {
				streamErr = r.feed.Delta(x.inv.Session.ID, protocol.ConversationDraft{ID: out.record.ID, Turn: x.inv.Run.Turn, Author: "assistant", Speaker: speaker, SpeakerRole: speakerRole, Parts: []protocol.ConversationPart{{Kind: "text", Data: tail}}})
			}
		}
		return streamErr == nil
	}, model.StreamRecovery{
		QuotaDeadline: x.persistence.deadline,
		Progress: func(phase model.RetryPhase) {
			if retryAttempt == 0 || streamCtx.Err() != nil {
				return
			}
			// Keep progress on the replacement draft. Reconnects see the
			// same stage, and committing this ID removes all transient parts.
			data, _ := json.Marshal(map[string]any{
				"type": "model_retry_progress", "id": retryRequest,
				"attempt": retryAttempt, "phase": phase,
			})
			_ = r.feed.Delta(x.inv.Session.ID, protocol.ConversationDraft{
				ID: out.record.ID, Turn: x.inv.Run.Turn, Author: "assistant", Speaker: speaker, SpeakerRole: speakerRole,
				Parts: []protocol.ConversationPart{{Kind: "resource", Data: json.RawMessage(data)}},
			})
		},
		Reset: func() {
			out = newOutput()
			speakerFilter = newSpeakerPrefixFilter(speaker)
			firstTextID = ""
			reads = &streamedReads{priorIDs: priorIDs}
		},
		Empty: func() bool {
			if !canRetryEmpty || out.record.Metadata.Runtime.Inference.Persistent != nil {
				return false
			}
			out.flush()
			return out.empty(speaker)
		},
	})
	if failure, ok := err.(*model.Failure); ok && failure.EmptyResponse {
		// Preserve the explicit empty-reply notice once recovery is spent.
		err = nil
	}
	if streamErr == nil && err == nil && speakerFilter != nil {
		if tail := speakerFilter.flush(); tail != "" {
			streamErr = r.feed.Delta(x.inv.Session.ID, protocol.ConversationDraft{ID: out.record.ID, Turn: x.inv.Run.Turn, Author: "assistant", Speaker: speaker, SpeakerRole: speakerRole, Parts: []protocol.ConversationPart{{Kind: "text", Data: tail}}})
		}
	}
	steered := Steered(streamCtx) && x.ctx.Err() == nil && (err == nil || model.Classify(err).Kind == model.Cancelled)
	endModelStep()
	if steered {
		reads.close()
	}
	if streamErr != nil {
		err = streamErr
	}
	out.order()
	if speaker != "" {
		for i := range out.blocks {
			if out.blocks[i].Kind != "text" {
				continue
			}
			if tc, ok := out.blocks[i].Data.(*canonical.TextContent); ok && tc != nil {
				tc.Text = canonical.StripSpeakerTag(tc.Text)
			}
		}
	}
	x.names.restore(out.blocks)
	if err == nil {
		out.separateRepeatedCalls(state.Records)
	}
	empty := out.empty("")
	if err == nil && !steered && !empty && x.persistence.mode == model.PersistentResponses && out.record.Metadata.Runtime.Inference.Persistent == nil {
		// A response without replay state cannot safely start a second native budget.
		x.persistence.mode = model.PersistentManaged
	}
	var billing []canonical.Record
	for _, attempt := range attempts {
		billing = append(billing, r.observationRecord(x, binding, purpose, attempt))
	}
	finish := canonical.Completed
	if x.ctx.Err() != nil || steered {
		finish = canonical.Interrupted
	} else if err != nil {
		finish = canonical.Failed
	}
	message := canonical.NewMessage(canonical.Assistant)
	message.Sources = out.sources
	message.PartCount = uint64(len(out.blocks))
	for _, block := range out.blocks {
		// A response whose stream failed or was steered mid-flight never
		// requested its tools: the source reader emits calls only after
		// a completed stream.
		if block.Data != nil && (err == nil && !steered || block.Kind != "tool_request") {
			message.Content = append(message.Content, x.historyBlock(block))
		}
	}
	message.Model = &binding.Config.Model
	message.Finish = &finish
	out.record.Metadata.Runtime.OutputLimitReached = out.limited
	if !finalHandoff && empty && err == nil && x.ctx.Err() == nil && !steered && !out.limited {
		if successfulTool(state.Records) {
			out.record.Metadata.Runtime.UserVisible = false
		} else {
			message.Content = []canonical.Block{canonical.Text(0, "The model returned an empty response. Please resend your message to continue.")}
			out.record.Metadata.Presentation = nil
			message.PartCount = 1
			out.record.Metadata.Runtime.Notes = &canonical.OperationNotes{EmptyResponse: true}
		}
	}
	out.record.Data = &message
	keepReply := len(message.Content) > 0 || !steered && (out.finished || out.limited)
	if !keepReply && retryAttempt > 0 && len(billing) > 0 {
		// A failed or steered resend may have progress but no message.
		// Its hidden observation must retire the draft as well.
		billing[len(billing)-1].ID = out.record.ID
	}
	if len(billing) > 0 && keepReply {
		last := billing[len(billing)-1]
		billing = billing[:len(billing)-1]
		message.Usage = last.Message().Usage
		out.record.Metadata.Execution = last.Metadata.Execution
		if execution := out.record.Metadata.Execution; execution != nil && mainContextWindow(out.record) > mediumContextWindowThreshold {
			for _, block := range message.Content {
				if block.Kind == "tool_request" {
					execution.CostAwareAdmission = true
					execution.ColdPreviewBytes = coldPreviewBytes(out.record, &message)
					execution.HotPrefixReserve = hotPrefixReserve(out.record, &message)
					execution.FoldAtCompaction = deferToolFold(binding, x.inv.Compaction, state.Records, out.record)
					execution.PreservePaidSegment = preservePaidSegment(state.Records, out.record)
					break
				}
			}
		}
	}
	if finalHandoff && err == nil && !steered && x.ctx.Err() == nil {
		if keepReply {
			if empty {
				out.record.Metadata.Runtime.AgentVisible, out.record.Metadata.Runtime.UserVisible = false, false
			}
			billing = append(billing, out.record)
		}
		// Publish the handoff and its partial status in one transaction.
		if e := r.saveWithProvider(x.ctx, x.inv.Session.ID, &binding.Provider, append(billing, r.childTurnLimitNote(x))...); e != nil {
			return e
		}
		return errChildHandedOff
	}
	if len(billing) > 0 {
		if e := r.saveWithProvider(context.WithoutCancel(x.ctx), x.inv.Session.ID, &binding.Provider, billing...); e != nil {
			return e
		}
	}
	if keepReply {
		if e := r.saveWithProvider(context.WithoutCancel(x.ctx), x.inv.Session.ID, &binding.Provider, out.record); e != nil {
			return e
		}
	}
	if x.ctx.Err() != nil {
		return x.ctx.Err()
	}
	if steered {
		return errQueuedSteer
	}
	if err != nil {
		failure := model.Classify(err)
		code := string(failure.Kind)
		failed := canonical.NewMessage(canonical.Assistant)
		failed.Error = &canonical.ResponseError{Code: &code, Message: failure.Message, RetryExhausted: failure.Exhausted, RetryWaitExhausted: failure.WaitExhausted}
		failed.Finish = &finish
		record := canonical.NewRecord(x.inv.Run.Turn, "message", failed, r.clock.Now())
		record.Provenance.Author = "assistant"
		runtime := canonical.DefaultRuntime()
		runtime.AgentVisible = false
		record.Metadata.Runtime = &runtime
		x.failedInferenceRecord, x.inferenceCause = record.ID, err
		return r.save(x.ctx, x.inv.Session.ID, record)
	}
	if reads.adopt(out.blocks) {
		x.streamReads, reads = reads, nil
	}
	return nil
}

func (out *streamOutput) slot(id, kind string) *canonical.Block {
	key := id + "\x00" + kind
	if index, ok := out.slots[key]; ok {
		return &out.blocks[index]
	}
	index := len(out.blocks)
	out.slots[key] = index
	block := canonical.Block{Index: uint64(index), Kind: kind}
	switch kind {
	case "text":
		block.Data = &canonical.TextContent{}
	case "thinking":
		block.Data = &canonical.Thinking{}
	case "tool_request":
		out.toolSlots = append(out.toolSlots, index)
	}
	out.blocks = append(out.blocks, block)
	out.builders = append(out.builders, nil)
	return &out.blocks[index]
}

func (out *streamOutput) appendDelta(id, kind, delta string) {
	if delta == "" {
		return
	}
	key := id + "\x00" + kind
	index, ok := out.slots[key]
	if !ok {
		out.slot(id, kind)
		index = out.slots[key]
	}
	b := out.builders[index]
	if b == nil {
		b = &strings.Builder{}
		switch data := out.blocks[index].Data.(type) {
		case *canonical.TextContent:
			if data.Text != "" {
				b.WriteString(data.Text)
			}
		case *canonical.Thinking:
			if data.Text != "" {
				b.WriteString(data.Text)
			}
		}
		out.builders[index] = b
	}
	b.WriteString(delta)
}

func (out *streamOutput) flushSlot(id, kind string) {
	if index, ok := out.slots[id+"\x00"+kind]; ok && index < len(out.builders) && index < len(out.blocks) {
		if b := out.builders[index]; b != nil {
			switch data := out.blocks[index].Data.(type) {
			case *canonical.TextContent:
				data.Text = b.String()
			case *canonical.Thinking:
				data.Text = b.String()
			}
			out.builders[index] = nil
		}
	}
}

func (out *streamOutput) receive(part fantasy.StreamPart) error {
	if replay := model.StreamPersistent(part); replay != nil && out.record.Metadata.Runtime != nil && out.record.Metadata.Runtime.Inference != nil {
		out.record.Metadata.Runtime.Inference.Persistent = replay
	}
	if sources, ok := model.StreamSources(part); ok {
		out.sources = sources
	}
	if index, ok := model.PartIndex(part); ok {
		if out.indices == nil {
			out.indices = map[string]uint64{}
		}
		kind := ""
		switch part.Type {
		case fantasy.StreamPartTypeTextStart, fantasy.StreamPartTypeTextDelta, fantasy.StreamPartTypeTextEnd:
			kind = "text"
		case fantasy.StreamPartTypeReasoningStart, fantasy.StreamPartTypeReasoningDelta, fantasy.StreamPartTypeReasoningEnd:
			kind = "thinking"
		case fantasy.StreamPartTypeToolInputStart, fantasy.StreamPartTypeToolInputDelta, fantasy.StreamPartTypeToolInputEnd, fantasy.StreamPartTypeToolCall:
			kind = "tool_request"
		}
		if kind != "" {
			out.indices[part.ID+"\x00"+kind] = index
		}
	}
	switch part.Type {
	case fantasy.StreamPartTypeTextStart:
		out.slot(part.ID, "text")
	case fantasy.StreamPartTypeTextDelta:
		out.appendDelta(part.ID, "text", part.Delta)
	case fantasy.StreamPartTypeReasoningStart:
		out.slot(part.ID, "thinking")
	case fantasy.StreamPartTypeReasoningDelta:
		out.appendDelta(part.ID, "thinking", part.Delta)
	case fantasy.StreamPartTypeReasoningEnd:
		out.flushSlot(part.ID, "thinking")
		return model.ApplyStreamMetadata(out.slot(part.ID, "thinking"), part)
	case fantasy.StreamPartTypeToolInputStart, fantasy.StreamPartTypeToolInputDelta:
		out.slot(part.ID, "tool_request")
	case fantasy.StreamPartTypeToolCall:
		if out.calls[part.ID] {
			return nil
		}
		out.calls[part.ID] = true
		block := out.slot(part.ID, "tool_request")
		block.Data = &canonical.ToolRequest{ID: part.ID, Name: part.ToolCallName, Arguments: json.RawMessage(part.ToolCallInput)}
		return model.ApplyStreamMetadata(block, part)
	case fantasy.StreamPartTypeFinish:
		out.finished = true
		out.limited = part.FinishReason == fantasy.FinishReasonLength
	case fantasy.StreamPartTypeError:
		return part.Error
	}
	return nil
}

func (out *streamOutput) separateRepeatedCalls(records []canonical.Record) {
	if len(out.calls) == 0 {
		return
	}
	seen := map[string]bool{}
	for _, record := range records {
		if message := record.Message(); message != nil {
			for _, block := range message.Content {
				if call, ok := block.Data.(*canonical.ToolRequest); ok && out.calls[call.ID] {
					seen[call.ID] = true
				}
			}
		}
	}
	for position, block := range out.blocks {
		if call, ok := block.Data.(*canonical.ToolRequest); ok && seen[call.ID] {
			call.ID = canonical.ToolCallOccurrenceID(out.record.ID, position)
		}
	}
}

func (out *streamOutput) empty(speaker string) bool {
	if out.limited {
		return false
	}
	for _, block := range out.blocks {
		switch value := block.Data.(type) {
		case *canonical.TextContent:
			text := value.Text
			if speaker != "" {
				text = canonical.StripSpeakerTag(text)
			}
			if strings.TrimSpace(text) != "" {
				return false
			}
		case *canonical.Thinking:
			if strings.TrimSpace(value.Text) != "" || value.Signature != nil && *value.Signature != "" {
				return false
			}
		case nil:
		default:
			return false
		}
	}
	return true
}
func successfulTool(records []canonical.Record) bool {
	last := lastMessage(records)
	if last == nil {
		return false
	}
	found := false
	for _, block := range last.Content {
		if value, ok := block.Data.(*canonical.ToolResponse); ok {
			found = true
			if value.Status != canonical.ToolSuccess {
				return false
			}
			if value.Format == canonical.MCPError {
				return false
			}
		}
	}
	return found
}

// Fast transient failures keep the first retry quiet (Attempt 0) to avoid UI
// jitter. Once an attempt already waited visibly—either a stream idle stall or
// at least visibleFirstRetryElapsed—showing Attempt 1 immediately lets the user
// see that recovery is underway instead of staring at a silent spinner.
const visibleFirstRetryElapsed = 15 * time.Second

func showFirstRetry(attempt model.Attempt) bool {
	if attempt.Failure == nil {
		return false
	}
	return attempt.Failure.Kind == model.Quota || attempt.Failure.StreamStalled() || attempt.Finished.Sub(attempt.Started) >= visibleFirstRetryElapsed
}

// retryRecord is the observation of an attempt that waits to be sent again,
// which the conversation shows as the request's retry row. It is the attempt's
// only record: its usage and timing are not observed a second time.
//
// Fast failures number the first retry 0, which shows no row; slow failures
// and stream stalls number retries from 1 so recovery is visible at once.
func (r *Runtime) retryRecord(x *execution, binding model.Binding, purpose canonical.Purpose, attempt model.Attempt, visibleFirst bool) canonical.Record {
	record := r.observationRecord(x, binding, purpose, attempt)
	number, limit, delay := attempt.Index, attempt.RetryLimit, uint64(attempt.RetryDelay.Milliseconds())
	if visibleFirst {
		number++
		limit = max(limit, number)
	} else {
		limit = max(limit-min(limit, 1), number)
	}
	code := string(attempt.Failure.Kind)
	message := attempt.Failure.Message
	record.Metadata.Execution.Retry = &protocol.ConversationRecoveryRetry{Attempt: number, Limit: &limit, DelayMs: &delay, Status: attempt.Status, Code: &code, Error: &message}
	record.Metadata.Runtime.UserVisible = true
	return record
}

func (r *Runtime) observationRecord(x *execution, binding model.Binding, purpose canonical.Purpose, attempt model.Attempt) canonical.Record {
	message := canonical.NewMessage(canonical.Assistant)
	message.Model = &binding.Config.Model
	if usageReported(attempt.Usage) {
		usage := attempt.Usage
		message.Usage = &usage
	}
	record := canonical.NewRecord(x.inv.Run.Turn, "message", message, attempt.Finished)
	record.Provenance.Author = "assistant"
	elapsed := uint64(max(0, attempt.Finished.Sub(attempt.Started).Microseconds()))
	timing := canonical.Timing{ElapsedUs: &elapsed}
	if attempt.FirstToken != nil {
		first := uint64(max(0, attempt.FirstToken.Sub(attempt.Started).Microseconds()))
		timing.FirstTokenUs = &first
	}
	observation := protocol.DefaultConversationObservationRequest()
	observation.ID = attempt.RequestID
	observation.Turn = x.inv.Run.Turn
	observation.Model = binding.Config.Model
	observation.TimestampMs = attempt.RequestStarted.UnixMilli()
	observed := protocol.DefaultConversationObservationAttempt()
	observed.Index = attempt.Index + 1
	observed.Transport = "http"
	observed.HeadersUs, observed.ResponseUs = attempt.ResponseUs, attempt.ResponseUs
	observed.RequestBytes, observed.DispatchUs, observed.RequestSentUs = attempt.RequestBytes, attempt.DispatchUs, attempt.RequestSentUs
	observed.Categories, observed.CompleteContext = attempt.Categories, attempt.CompleteContext
	observed.ResponsesBoundary = attempt.ResponsesBoundary
	observed.ReasoningStreamed = attempt.ReasoningStreamed
	observed.ElapsedUs = &elapsed
	observed.FirstTokenUs = timing.FirstTokenUs
	observed.Status = attempt.Status
	observed.Outcome = protocol.ConversationObservationOutcomeSucceeded
	if attempt.Failure != nil {
		observed.Outcome = protocol.ConversationObservationOutcomeFailed
		if attempt.Failure.Kind == "cancelled" {
			observed.Outcome = protocol.ConversationObservationOutcomeCancelled
		}
	}
	if attempt.Usage.Input != nil && attempt.Usage.Output != nil {
		usage := protocol.ConversationUsage{Input: *attempt.Usage.Input, Output: *attempt.Usage.Output}
		if attempt.Usage.CacheRead != nil {
			usage.CachedInput = *attempt.Usage.CacheRead
		}
		if attempt.Usage.Reasoning != nil {
			usage.Reasoning = *attempt.Usage.Reasoning
		}
		observed.Usage = &usage
	}
	observed.CacheReported = attempt.Usage.CacheRead != nil
	observed.ReasoningReported = attempt.Usage.Reasoning != nil
	observation.Attempts = []protocol.ConversationObservationAttempt{observed}
	scope := model.Scope(binding)
	selected := capturedModel(binding)
	if selected.Context > 0 {
		observation.ContextLimit = &selected.Context
	}
	occupied := attempt.Usage.Total
	if attempt.Context != nil {
		occupied = attempt.Context
	}
	record.Metadata.Execution = &canonical.Execution{Source: &scope, Purpose: &purpose, Timing: &timing, Observation: &observation, ContextTokens: occupied}
	runtime := canonical.DefaultRuntime()
	runtime.UserVisible = false
	runtime.AgentVisible = false
	record.Metadata.Runtime = &runtime
	return record
}

func (out *streamOutput) order() {
	type slot struct {
		block    canonical.Block
		index    uint64
		kind     int
		position int
	}
	out.flush()
	var slots []slot
	for key, position := range out.slots {
		block := out.blocks[position]
		if block.Data == nil {
			continue
		}
		index := uint64(position)
		if source, ok := out.indices[key]; ok {
			index = source
		}
		kind := 0
		switch block.Kind {
		case "thinking":
			kind = 1
		case "redacted_thinking":
			kind = 2
		case "tool_request":
			kind = 3
		}
		slots = append(slots, slot{block, index, kind, position})
	}
	// Arrival order settles ties; map iteration above has none.
	slices.SortFunc(slots, func(a, b slot) int {
		return cmp.Or(cmp.Compare(a.index, b.index), cmp.Compare(a.kind, b.kind), cmp.Compare(a.position, b.position))
	})
	out.blocks = nil
	for _, slot := range slots {
		slot.block.Index = uint64(len(out.blocks))
		out.blocks = append(out.blocks, slot.block)
	}
	for i, block := range out.blocks {
		if redacted, ok := block.Data.(*canonical.RedactedThinking); ok {
			var before *uint64
			if i+1 < len(out.blocks) {
				next := out.blocks[i+1].Index
				before = &next
			}
			redacted.Before = make([]*uint64, len(redacted.Data))
			for j := range redacted.Before {
				redacted.Before[j] = before
			}
		}
	}
}

// mainRequest assembles the system prompt, declared tools and projected
// history of a main model step. Compaction reuses it unchanged so a summary
// request shares the provider prompt cache of the conversation it replaces.
func (r *Runtime) mainRequest(x *execution, binding model.Binding, state store.AgentState, instruction string, includePrivate bool) (model.Request, error) {
	if store.DiscussionOnly(x.inv.Session) {
		state.Context.Guides = nil
	}
	system := prompt.System(instruction, state.Context)
	tools := r.declarations(x, binding, state)
	schemas := map[string]json.RawMessage{}
	for _, tool := range tools {
		if captured := findTool(x.tools, tool.Name); captured != nil && len(captured.SchemaJSON) > 0 {
			schemas[tool.Name] = captured.SchemaJSON
		}
	}
	projected, err := r.projectModelReferences(x.ctx, model.VisibleAnsweredRecords(state.Records))
	if err != nil {
		return model.Request{}, err
	}
	if err := r.hydrateModelToolResults(x.ctx, projected); err != nil {
		return model.Request{}, err
	}
	if !x.sessionRoute {
		projectContextPressure(projected, state.Records, tools)
	}
	projected = x.output.Project(projected)
	projectPlanReceipts(projected)
	hydrated, attachmentAssets, err := r.hydrateAttachments(x, projected)
	if err != nil {
		return model.Request{}, err
	}
	projected = hydrated
	assets, err := r.modelAssetsWith(x.ctx, projected, attachmentAssets)
	if err != nil {
		return model.Request{}, err
	}
	if includePrivate {
		projected = x.projectPrivateTools(projected)
	}
	projected, tools, schemas = x.names.request(projected, tools, schemas)
	if err = r.toolMediaAssets(x.ctx, binding, projected, assets); err != nil {
		return model.Request{}, err
	}
	var deferred []string
	if binding.Provider.Api == protocol.ConversationModelApiPlugin && len(tools) != 0 {
		deferred = r.deferredToolNames(x, state)
	}
	return model.Request{Persistent: x.persistence.mode, DeferredTools: deferred, System: system, Records: projected, SpeakerLabels: groupChatSpeakerLabels(x.inv, projected), Tools: tools, ToolSchemas: schemas, Assets: assets, Delegated: x.inv.Session.Delegation != nil}, nil
}
