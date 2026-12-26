package engine

import (
	"container/list"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/kernel"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// settlementRetry spaces repeated attempts to make a turn's end durable.
const settlementRetry = time.Second

var errSettleStoppedChildren = errors.New("settle children before finishing a stopped turn")
var errChildHandedOff = errors.New("partial child handoff recorded")

// stoppedStatus names the end of a turn whose context was cancelled. Only a
// Node that is shutting down interrupts; every deliberate stop, of the turn
// itself or of a child through its parent, is cancelled.
func (r *Runtime) stoppedStatus() protocol.ConversationStatus {
	if r.ctx.Err() != nil {
		return protocol.ConversationStatusInterrupted
	}
	return protocol.ConversationStatusCancelled
}

func (r *Runtime) execute(x *execution) {
	releaseHistory := sync.OnceFunc(func() { r.idleState(x.inv.Session.ID) })
	defer releaseHistory()
	if r.working != nil {
		defer r.working()()
	}
	x.timeline = newTimeline(r.clock)
	x.trace = kernel.OpenTurnTrace(x.inv.Run.Turn.String())
	defer x.trace.Close()
	finishTrace := x.trace.Begin("turn", "native")
	completed := false
	defer func() { finishTrace(!completed) }()
	var err error
	if store.RoutedFollowUpTurn(x.inv.Run) {
		if r.loadRoutedFollowUp == nil || x.inv.AuthorizationFailure != nil {
			err = wrapTurnStage("routed_follow_up", "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "routed task follow-up authority is unavailable"})
		} else {
			err = wrapTurnStage("routed_follow_up", "", r.loadRoutedFollowUp(x.ctx, x.inv))
		}
	}
	if err == nil {
		if r.hooksForTurn != nil && !store.DiscussionOnly(x.inv.Session) {
			x.hooks = r.hooksForTurn(x.ctx, x.inv)
		}
		err = r.recoveredTurn(x)
	}
	r.drainOperations(x)
	// Final effects use the Node lifetime, independently of the stopped request.
	ctx := context.WithoutCancel(x.ctx)
	// A stopped or failed turn settles its unanswered calls before the
	// foreground cancellation notes, in the source order.
	var settleErr error
	if err != nil || x.ctx.Err() != nil {
		settleErr = r.settleCalls(ctx, x)
	}
	stoppedBeforeSettling := x.ctx.Err() != nil
	childrenSettled := r.cancelForeground(x)
	settledStop := stoppedBeforeSettling && childrenSettled
	cleanupErr := r.closeTools(x)
	status := protocol.ConversationStatusCompleted
	var failure *protocol.Fault
	cause := err
	if errors.Is(context.Cause(x.ctx), errLongTaskDeadline) {
		status, failure = protocol.ConversationStatusFailed, longTaskFault(errLongTaskDeadline.Error())
	} else if x.ctx.Err() != nil {
		status = r.stoppedStatus()
	} else if err != nil {
		status = protocol.ConversationStatusFailed
		failure = model.Fault(err)
	}
	if cleanupErr != nil {
		status = protocol.ConversationStatusFailed
		cause, failure = wrapTurnStage("cleanup", "", cleanupErr), model.Fault(cleanupErr)
	}
	if status == protocol.ConversationStatusCancelled || status == protocol.ConversationStatusInterrupted {
		r.feed.Seal(x.inv.Session.ID, x.inv.Run.Turn)
		if settleErr != nil {
			failure = model.Fault(settleErr)
		}
	}
	// Completion hooks belong to turns that ran to their end. A stopped turn
	// and a stopping Node run none.
	if x.ctx.Err() == nil {
		// The Turn End status is the turn's: completed or failed. After Tool
		// hooks report a call as succeeded or failed.
		hookStatus := "completed"
		if status != protocol.ConversationStatusCompleted {
			hookStatus = "failed"
		}
		if hookErr := x.turnHooks().Complete(x.ctx, hookStatus); hookErr != nil && (x.ctx.Err() == nil || !turnEndHookCancelled(hookErr)) {
			status = protocol.ConversationStatusFailed
			cause, failure = wrapTurnStage("hooks", "", hookErr), model.Fault(hookErr)
		}
	}
	// The turn's phases are stored once its work has ended, before its end.
	if phasesErr := r.save(ctx, x.inv.Session.ID, r.phasesRecord(x)); phasesErr != nil && status == protocol.ConversationStatusCompleted {
		status = protocol.ConversationStatusFailed
		cause, failure = wrapTurnStage("phases", "", phasesErr), model.Fault(phasesErr)
	}
	r.mu.Lock()
	child := r.children[x.inv.Run.Turn]
	r.mu.Unlock()
	var run protocol.ConversationRun
	var successor *protocol.ConversationRun
	var reviewEntry *protocol.ConversationEntry
	var reviewQuestion *protocol.ConversationQuestion
	// Settlement can publish a successor before this worker's observers
	// return. Never mark the successor's snapshot idle when we unwind.
	releaseHistory()
	// The turn keeps its owner until its end is durable. Retries do not run
	// the model, tools, hooks or cleanup again.
	reported := false
	finishUnknown := false
	mainTask := child == nil && x.inv.Session.Delegation == nil && x.inv.Run.Kind == protocol.ConversationRunKindTask
	var completion TurnCompletion
	// A module-admitted channel message needs its reply even in a discussion.
	// The Node routes that completion back to the admitting module.
	channelInput := x.inv.Message.ExternalSender != nil && x.inv.Run.TurnOrigin != nil
	if mainTask && r.turnCompletion != nil && r.ctx.Err() == nil && (!store.DiscussionOnly(x.inv.Session) || channelInput) {
		completion = r.turnCompletion(r.ctx, x.inv)
	}
	var unlock, releaseSession func()
	defer func() {
		if unlock != nil {
			unlock()
		}
		if releaseSession != nil {
			releaseSession()
		}
	}()
	finish := func(db *sql.Conn) error {
		successor, reviewEntry, reviewQuestion = nil, nil, nil
		var changes []protocol.Event
		var err error
		finishStatus := status
		if !childrenSettled {
			finishStatus = protocol.ConversationStatusInterrupted
		} else if status == protocol.ConversationStatusCompleted && x.ctx.Err() != nil {
			finishStatus = r.stoppedStatus()
		}
		run, changes, err = store.FinishTurn(ctx, db, x.inv.Run.Turn, finishStatus, failure, r.clock.Now())
		if err != nil {
			return err
		}
		// A Stop committed during cleanup or the completion hook may not
		// have reached the runtime yet. FinishTurn applies the durable
		// decision. Roll back this write so children can finish first.
		if run.Status == protocol.ConversationStatusCancelled && !settledStop && x.inv.Session.Delegation == nil {
			return errSettleStoppedChildren
		}
		if run.Status == protocol.ConversationStatusCompleted && (child != nil || x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil) {
			var guidanceEvents []protocol.Event
			successor, guidanceEvents, err = store.NextChildGuidance(ctx, db, run.Turn)
			if err != nil {
				return err
			}
			changes = append(changes, guidanceEvents...)
		}
		var reviewEvents []protocol.Event
		reviewEntry, reviewQuestion, reviewEvents, err = store.PublishPlanReview(ctx, db, x.inv.Run.Turn, r.clock.Now())
		if err != nil {
			return err
		}
		changes = append(changes, reviewEvents...)
		_, err = store.RecordEvents(ctx, db, r.node, changes)
		return err
	}
	for {
		unlock = r.LockPublication()
		if completion.Settle != nil && releaseSession == nil {
			releaseSession = r.holdTurnSettlement(x.inv.Session.ID)
		}
		if finishUnknown {
			// An uncertain commit may already have ended this turn, including
			// its guidance and review changes. Inspect it before another write.
			var current protocol.ConversationRun
			err = r.db.Read(r.ctx, func(db *sql.Conn) error {
				var err error
				current, err = store.ReadAgentRun(r.ctx, db, x.inv.Run.Turn)
				return err
			})
			if err == nil {
				if current.FinishedMs != nil {
					run = current
					break
				}
				finishUnknown = false
			}
		}
		if !finishUnknown {
			err = r.db.Write(ctx, finish)
			if err == nil {
				// A recovered commit can already have a successor. Handoff
				// requires confirmation under the same publication lock.
				if run.Status == protocol.ConversationStatusCompleted {
					r.responsesHistory.CompleteAt(x.ctx, r.clock.Now())
				}
				break
			}
			fault, ok := errors.AsType[*protocol.Fault](err)
			finishUnknown = ok && fault.Code == protocol.ErrorCodeOutcomeUnknown
		}
		unlock()
		unlock = nil
		if errors.Is(err, errSettleStoppedChildren) {
			x.cancel()
			r.stopChildren(x)
			if !r.settleChildren(x, nil) {
				return
			}
			settledStop = true
			continue
		}
		// A stopping Node leaves the run to restart recovery.
		if !r.waitSettlementRetry(x, "finish", err, &reported) {
			return
		}
	}
	if run.Status == protocol.ConversationStatusCancelled && x.inv.Session.Delegation == nil {
		// The running turn can observe a committed stop and settle before the
		// notifier reaches it. Its successor still waits on publication.
		r.stopTurnCommands(run.Session, x)
	}
	completed = run.Status == protocol.ConversationStatusCompleted
	recordTurnFailure(run, cause)
	r.observeTurn(run, x.inv.Turn.Config.Mode, child != nil || x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil)
	if successor != nil {
		r.handoffChildGuidance(x, child, *successor)
	} else {
		r.stopChildCommands(x, run)
	}
	delivered := x.trace.Begin("publish", "native")
	r.publish()
	if reviewEntry != nil {
		r.feed.Publish(run.Session, protocol.ConversationChange{Kind: "entry", Data: *reviewEntry})
	}
	if reviewQuestion != nil {
		r.feed.Publish(run.Session, protocol.ConversationChange{Kind: "question", Data: *reviewQuestion})
	}
	r.feed.Publish(run.Session, protocol.ConversationChange{Kind: "run", Data: run})
	r.RefreshCommitted(run.Session)
	delivered(false)
	if x.inv.Session.Delegation != nil && *x.inv.Session.Delegation != nil {
		parent := (*x.inv.Session.Delegation).Session
		if successor != nil {
			r.RefreshCommitted(parent, run.Turn, successor.Turn)
		} else {
			r.RefreshCommitted(parent, run.Turn)
		}
	}
	// Packages observe every ended main task turn, whatever its status, once
	// its end is stored and published. A stopping Node calls none.
	unlock()
	unlock = nil
	if mainTask && r.ctx.Err() == nil && (completion.Settle != nil || completion.Observe != nil || r.afterTurn != nil) {
		x.observedMu.Lock()
		observed := x.observed
		x.observedMu.Unlock()
		if completion.Settle != nil {
			completion.Settle(r.ctx, run, observed)
			releaseSession()
			releaseSession = nil
			if r.ctx.Err() != nil {
				return
			}
		}
		if completion.Observe != nil {
			completion.Observe(r.ctx, run, observed)
		}
		if r.afterTurn != nil {
			r.afterTurn(r.ctx, x.inv, run, observed)
		}
	}
}

// holdTurnSettlement is registered under publication before finishing the
// turn. Release must run outside publication so the callback can use Node APIs.
func (r *Runtime) holdTurnSettlement(session protocol.SessionID) func() {
	if r.afterTurnSessions == nil {
		r.afterTurnSessions = make(map[protocol.SessionID]struct{})
	}
	r.afterTurnSessions[session] = struct{}{}
	return func() {
		unlock := r.LockPublication()
		delete(r.afterTurnSessions, session)
		unlock()
		r.Wake()
	}
}

func turnEndHookCancelled(err error) bool {
	// The hook binding reports a recorded process cancellation as unavailable.
	// Match the exact fault, not a combined hook or receipt failure.
	if fault, ok := errors.AsType[*protocol.Fault](err); ok {
		return fault.Code == protocol.ErrorCodeUnavailable && fault.Message == string(protocol.HooksPhaseTurnEnd)+" hook failed: cancelled"
	}
	return errors.Is(err, context.Canceled)
}

func (r *Runtime) waitSettlementRetry(x *execution, operation string, err error, reported *bool) bool {
	if r.ctx.Err() != nil {
		return false
	}
	if !*reported {
		*reported = true
		logging.Emit(slog.LevelError, slog.String("area", "agent"), slog.String("phase", logging.Failed), slog.String("operation", operation),
			slog.String("session", x.inv.Session.ID.String()), slog.String("turn", x.inv.Run.Turn.String()), slog.String("exception", err.Error()))
	}
	return r.clock.Sleep(r.ctx, settlementRetry) == nil
}

func inputRecord(turn protocol.TurnID, input protocol.ConversationInput, nowClock *Runtime) canonical.Record {
	var blocks []canonical.Block
	if len(input.References) > 0 {
		blocks = append(blocks, inputReferenceBlock(input.References, nil))
	}
	index := uint64(len(blocks))
	blocks = append(blocks, canonical.Text(index, input.Text))
	var contextPart *uint64
	if ctxText := strings.TrimSpace(input.Context); ctxText != "" {
		cp := uint64(len(blocks))
		contextPart = &cp
		blocks = append(blocks, canonical.Text(cp, ctxText))
	}
	for _, id := range input.Attachments {
		mime := ""
		blocks = append(blocks, canonical.Block{Index: uint64(len(blocks)), Kind: "file", Data: &canonical.FileContent{File: canonical.FileRef{URI: attachmentPrefix + id.String(), Mime: &mime}}})
	}
	record := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, blocks...), nowClock.clock.Now())
	record.Provenance.Author = "user"
	source := canonical.InputUser
	record.Metadata.Input = &canonical.Input{Turn: &turn, Source: &source, TextPart: &index, ContextPart: contextPart, References: input.References, ExternalSender: input.ExternalSender}
	return record
}

func (r *Runtime) invocationInput(inv *store.AgentInvocation) canonical.Record {
	record := inputRecord(inv.Run.Turn, inv.Message, r)
	if inv.Session.Delegation != nil {
		source := canonical.InputParent
		record.Metadata.Input.Source = &source
	}
	if inv.Run.TurnOrigin != nil {
		origin := *inv.Run.TurnOrigin
		origin.Locales = maps.Clone(origin.Locales)
		record.Metadata.Input.TurnOrigin = &origin
	}
	return record
}

func (r *Runtime) turn(x *execution) error {
	defer func() { x.streamReads.close() }()
	x.startedAt = r.clock.Now()
	inv := x.inv
	groupInput := inv.Turn.Roles.GroupReplyTo
	if groupInput != nil && *groupInput == inv.Run.Turn {
		// The queue releases the other group members when this shared input
		// is recorded, even if the first member's model fails to start.
		if err := r.save(x.ctx, inv.Session.ID, r.invocationInput(inv)); err != nil {
			return wrapTurnStage("setup", "", err)
		}
	}
	if err := r.captureResources(x); err != nil {
		return wrapTurnStage("resources", "", err)
	}
	if backend := r.matchExternalBackend(x.ctx, inv); backend != nil {
		return r.runExternalTurn(x, backend)
	}
	if r.authorizeProvider != nil {
		if err := r.authorizeProvider(x.ctx, inv); err != nil {
			return wrapTurnStage("authorization", "", err)
		}
	}
	if inv.AuthorizationFailure != nil {
		return wrapTurnStage("authorization", "", inv.AuthorizationFailure)
	}
	if inv.Provider == nil {
		return wrapTurnStage("model_capture", "", &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "captured model provider is unavailable"})
	}
	binding, err := model.Capture(*inv.Provider, inv.Turn.Config, inv.Secret, inv.Session.ID)
	if err != nil {
		return wrapTurnStage("model_capture", "", err)
	}
	binding.Turn = inv.Turn.ID
	binding.Discussion = inv.Session.IsSailryBotDiscussion()
	if x.persistence.mode != "" && !capturedModel(binding).Tools {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "long tasks require a model with tool support"}
	}
	x.contextLimit = model.ContextLimit(binding)
	if r.modelContextForTurn != nil {
		x.modelContext, err = r.modelContextForTurn(x.ctx, inv)
		if err != nil {
			return wrapTurnStage("model_capture", "", err)
		}
	}
	selected := x.trace.Begin("select", "native")
	languageModel, err := r.model(x.ctx, binding)
	selected(err != nil)
	if err != nil {
		return wrapTurnStage("model_resolve", "", err)
	}
	x.sessionRoute = model.RouteOf(languageModel, inv.Session.ID).Session
	catalog := x.trace.Begin("catalog", "native")
	err = r.captureTools(x)
	catalog(err != nil)
	if err != nil {
		return wrapTurnStage("tools", "", err)
	}
	loaded := x.trace.Begin("history", "native")
	loadStart := time.Now()
	state, err := r.load(x.ctx, inv.Session.ID)
	x.startup.load = time.Since(loadStart)
	loaded(err != nil)
	if err != nil {
		return wrapTurnStage("history", "", err)
	}
	promptDone := x.trace.Begin("prompt", "native")
	if x.trace != nil {
		defer func() {
			if promptDone != nil {
				promptDone(true)
			}
		}()
	}
	policy := prompt.Policy(inv.Turn.Config.Mode, inv.Turn.Config.Permission, inv.Session.Delegation != nil)
	discussion := store.DiscussionOnly(inv.Session)
	if discussion {
		if inv.FullConversationTools {
			policy = policy + "\n\n" + fullConversationDiscussionPolicy()
		} else {
			policy = discussionPolicy()
		}
	}
	if x.assistantContext != "" {
		policy += "\n\n" + x.assistantContext
	}
	if x.rolePolicy != "" {
		policy += "\n\n" + x.rolePolicy
	}
	if x.modeContext != "" {
		policy += "\n\n" + x.modeContext
	}
	if inv.Session.Delegation == nil {
		if inv.Turn.Roles.Team != nil && !discussion {
			policy += "\n\n" + squadCoordinatorPolicy
		}
		if lead := strings.TrimSpace(inv.Turn.Roles.Instructions); lead != "" {
			policy += "\n\nTeam instructions\n" + lead
		}
	}
	if capturedModel(binding).Tools {
		if addition := capabilityInstructions(x, policy); addition != "" {
			policy += "\n\n" + addition
		}
	}
	// Full bypasses the sandbox only outside Plan. The prompt describes
	// the setting at admission; launches also require an actual OS sandbox.
	sandbox := protocol.DefaultSandboxSettings()
	if err = r.db.Read(x.ctx, func(db *sql.Conn) error {
		var err error
		sandbox, err = store.ReadSandboxSettings(x.ctx, db)
		return err
	}); err != nil {
		return wrapTurnStage("prompt", "", err)
	}
	sandboxed := sandbox.Enabled && process.SandboxSupported() && (inv.Turn.Config.Mode == protocol.WorkModePlan || inv.Turn.Config.Permission != protocol.PermissionFull)
	commands := capturedModel(binding).Tools && findTool(x.tools, "run_command") != nil
	environment := prompt.Environment(r.clock.Now(), inv.Turn.Config.Model, process.NewEnvironment(os.Environ()).Shell(), inv.Worktree.Project != nil, commands, sandboxed)
	personal, err := prompt.CapturePersonal(x.ctx, r.profile)
	if err != nil {
		return wrapTurnStage("prompt", "", err)
	}
	var guides map[string]canonical.Guide
	if !discussion {
		if inv.Worktree.Project == nil {
			if err = core.PrivateDirectory(inv.Worktree.Path); err != nil {
				return wrapTurnStage("prompt", "", err)
			}
		}
		guides, err = prompt.CaptureGuides(x.ctx, inv.Worktree.Path, nil, state.Context.Guides)
		if err != nil {
			return wrapTurnStage("prompt", "", err)
		}
	}
	promptDone(false)
	promptDone = nil
	var initial []canonical.Record
	if delta := prompt.Changes(state.Context, policy, environment, personal, guides); delta != nil {
		record := canonical.NewRecord(inv.Run.Turn, "configuration", &canonical.Configuration{Context: *delta}, r.clock.Now())
		record.Provenance.Author = "assistant"
		if err := validateInstructionRecord(record); err != nil {
			return wrapTurnStage("prompt", "", err)
		}
		initial = append(initial, record)
	}
	if inv.Run.Kind != protocol.ConversationRunKindCompaction {
		current := canonical.Context{Policy: &policy, Personal: &personal, Guides: guides}
		if err := validateInstructionContext(binding, current, inv.Session.Delegation != nil, r.systemPrompt); err != nil {
			return wrapTurnStage("prompt", "", err)
		}
		if !inv.Run.Notice && groupInput == nil {
			initial = append(initial, r.invocationInput(inv))
		}
	}
	saved := x.trace.Begin("input", "native")
	inputStart := time.Now()
	err = r.save(x.ctx, inv.Session.ID, initial...)
	x.startup.input = time.Since(inputStart)
	saved(err != nil)
	if err != nil {
		return wrapTurnStage("setup", "", err)
	}
	if inv.Run.Kind == protocol.ConversationRunKindTask {
		delivered, err := r.deliverBackground(x, true)
		if err != nil {
			return wrapTurnStage("orchestration", "", err)
		}
		if inv.Run.Notice && !delivered {
			return nil
		}
	}
	recoveries := 0
	compacted := false
	for {
		if err = x.ctx.Err(); err != nil {
			return err
		}
		reloaded := x.trace.Begin("reload", "native")
		state, err = r.reload(x.ctx, inv.Session.ID, state)
		reloaded(err != nil)
		if err != nil {
			return wrapTurnStage("history", "", err)
		}
		// An opaque native window reaches only the route that produced it;
		// another route first gets Sailry's readable handoff of it.
		if written, err := r.readableCheckpoint(x, binding, model.RouteOf(languageModel, inv.Session.ID), state, false); err != nil {
			return wrapTurnStage("history", "", err)
		} else if written {
			continue
		}
		if inv.Run.Kind == protocol.ConversationRunKindCompaction {
			return wrapTurnStage("compaction", "", r.compact(x, binding, model.RouteOf(languageModel, inv.Session.ID), state, true))
		}
		err = r.db.Read(x.ctx, func(db *sql.Conn) error {
			var err error
			state.Reviewed, err = store.AgentTurnReviewed(x.ctx, db, inv.Run.Turn)
			return err
		})
		if err != nil {
			return wrapTurnStage("orchestration", "", err)
		}
		if state.Reviewed {
			// A reviewed plan ends the turn without another model call; its
			// running children deliver their results later.
			return wrapTurnStage("orchestration", "", r.detachForeground(x))
		}
		// Each speaker sees the full discussion, but only resumes its own
		// tool calls and treats its own answer as a completed reply.
		turnRecords := state.Records
		if groupInput != nil && *groupInput != inv.Run.Turn {
			start := len(turnRecords)
			for start > 0 {
				rec := turnRecords[start-1]
				if rec.Turn == inv.Run.Turn || (rec.Metadata.Runtime != nil && rec.Metadata.Runtime.Steer) {
					start--
					continue
				}
				break
			}
			turnRecords = turnRecords[start:]
		}
		if calls := pending(turnRecords); len(calls) > 0 {
			x.restorePrivateArguments(calls)
			if err = r.runTools(x, state, calls); err != nil {
				return wrapTurnStage("tools", "", err)
			}
			continue
		}
		// One batch joins after tool results or a finished reply, before the
		// next inference. A failed step or exhausted child leaves it queued.
		budget := childBudgetFor(x, state)
		childLimited := budget.exhausted()
		if failed := lastMessage(turnRecords); !childLimited && !x.foregroundSteered && (failed == nil || failed.Error == nil) {
			joined, err := r.guidance(x)
			if err != nil {
				return wrapTurnStage("orchestration", "", err)
			}
			if joined {
				x.foregroundSteered = true
				x.doomSignature = ""
				x.doomStreak = 0
				x.modelSteps = 0
				continue
			}
		}
		selected, err := r.selectedAgent(x, state)
		if err != nil {
			return wrapTurnStage("orchestration", "", err)
		}
		if selected {
			continue
		}
		lastRecord := lastMessageRecord(turnRecords)
		var last *canonical.Message
		if lastRecord != nil {
			last = lastRecord.Message()
		}
		finishing := last != nil && last.Role == canonical.Assistant && last.Error == nil
		// A completed child can reopen a reply while its siblings are running.
		// A failed step takes no result: no model call would answer it.
		if last == nil || last.Error == nil {
			delivered, err := r.foregroundStep(x, finishing && !x.callbackPending)
			if err != nil {
				return wrapTurnStage("orchestration", "", err)
			}
			if delivered {
				continue
			}
		}
		if last != nil && last.Error != nil {
			if last.Error.Code != nil && *last.Error.Code == "context_overflow" && recoveries < 2 {
				if err = r.compact(x, binding, model.RouteOf(languageModel, inv.Session.ID), state, false); err != nil {
					return wrapTurnStage("compaction", "", err)
				}
				recoveries++
				compacted = true
				continue
			}
			// The model failed, not the delegated work: children keep running
			// and report to the next turn instead of being cancelled with it.
			if err = r.detachForeground(x); err != nil {
				return wrapTurnStage("orchestration", "", err)
			}
			if lastRecord.ID == x.failedInferenceRecord && x.inferenceCause != nil {
				return wrapTurnStage("inference", "", x.inferenceCause)
			}
			failure := &model.Failure{Kind: model.Other, Message: last.Error.Message, Exhausted: last.Error.RetryExhausted, WaitExhausted: last.Error.RetryWaitExhausted}
			if last.Error.Code != nil {
				failure.Kind = model.FailureKind(*last.Error.Code)
			}
			return wrapTurnStage("inference", "", failure)
		}
		if !x.callbackPending && inv.Run.Kind == protocol.ConversationRunKindTask {
			delivered, err := r.deliverBackground(x, false)
			if err != nil {
				return err
			}
			if delivered {
				state, err = r.reload(x.ctx, inv.Session.ID, state)
				if err != nil {
					return err
				}
			}
		}
		if x.compactRequested {
			focus := x.compactFocus
			x.compactRequested = false
			x.compactFocus = ""
			if err = r.compactWithFocus(x, binding, model.RouteOf(languageModel, inv.Session.ID), state, false, focus); err != nil {
				return err
			}
			compacted = true
			continue
		}
		if !compacted && shouldCompact(binding, state, inv.Compaction) {
			if err = r.compact(x, binding, model.RouteOf(languageModel, inv.Session.ID), state, false); err != nil {
				return err
			}
			// The carried user input can itself exceed the threshold. Try the
			// main request before considering another threshold compaction.
			compacted = true
			continue
		}
		if finishing && !x.callbackPending {
			if !childLimited && (r.hasQueuedSteer(x) || r.hasDirectSteer(x)) {
				continue
			}
			if x.persistence.mode != "" && !childLimited {
				again, err := r.continueLongTask(x, state.Records)
				if err != nil {
					return err
				}
				if again {
					continue
				}
			}
			const maxStopGateRetries = 2
			if inv.Run.Kind == protocol.ConversationRunKindTask && inv.Session.Delegation == nil && !childLimited && x.turnHooks().HasTurnEnd() && x.stopGateAttempts < maxStopGateRetries {
				feedback, hookErr := x.turnHooks().VerifyStop(x.ctx)
				if hookErr != nil {
					return wrapTurnStage("hooks", "", hookErr)
				}
				if feedback != "" {
					x.stopGateAttempts++
					gateText := fmt.Sprintf("<verification-gate>Turn verification hook blocked completion (attempt %d/%d). Fix the issues below and verify before finishing:\n%s\n</verification-gate>", x.stopGateAttempts, maxStopGateRetries, feedback)
					if gateRecord := prompt.ContextMessage(x.inv.Run.Turn, nil, []string{gateText}, r.clock.Now()); gateRecord != nil {
						if err := r.save(x.ctx, inv.Session.ID, *gateRecord); err != nil {
							return err
						}
					}
					continue
				}
			}
			return nil
		}
		if childLimited {
			return r.recordChildTurnLimit(x)
		}
		if inv.Session.Delegation == nil && r.maxModelSteps > 0 && x.modelSteps >= r.maxModelSteps {
			if err = r.detachForeground(x); err != nil {
				return err
			}
			value := &canonical.Note{Note: canonical.OperationNote{Kind: "turn_limit"}}
			record := canonical.NewRecord(x.inv.Run.Turn, "operation", &canonical.Operation{Kind: "note", Data: value}, r.clock.Now())
			record.Provenance.Author = "system"
			record.Metadata.Runtime = &canonical.Runtime{UserVisible: true, Notes: &canonical.OperationNotes{TurnLimit: true}}
			return r.save(x.ctx, x.inv.Session.ID, record)
		}
		observed := map[string]bool{}
		readResult := func(response *canonical.ToolResponse) (json.RawMessage, error) {
			return r.readToolResult(x.ctx, response)
		}
		for _, tool := range x.tools {
			if tool.BeforeModel == nil {
				continue
			}
			var ownerKey string
			switch {
			case tool.Binding != nil && tool.Binding.Owner.Name != "":
				ownerKey = "plugin:" + tool.Binding.Owner.Name
			case tool.LegacyPackage != "":
				ownerKey = "native:" + tool.LegacyPackage
			default:
				ownerKey = "tool:" + tool.Definition.Name
			}
			if observed[ownerKey] {
				continue
			}
			observed[ownerKey] = true
			stopped, err := tool.BeforeModel(x.ctx, state.Records, readResult)
			if err != nil {
				return err
			}
			if stopped {
				return r.settleForeground(x)
			}
		}
		x.modelSteps++
		inferred := x.trace.Begin("model", "native")
		err = r.infer(x, binding, languageModel, state, budget)
		inferred(err != nil && !errors.Is(err, errChildHandedOff) && !errors.Is(err, errQueuedSteer))
		if err != nil {
			if errors.Is(err, errChildHandedOff) {
				return nil
			}
			if errors.Is(err, errQueuedSteer) {
				x.modelSteps--
				continue
			}
			return err
		}
		compacted = false
		x.foregroundSteered = false
		x.callbackPending = false
	}
}

func (r *Runtime) clearStateCache() {
	r.stateMu.Lock()
	clear(r.stateIndex)
	r.stateLRU.Init()
	r.stateMu.Unlock()
}

// Let active turns reuse their history through compaction and settlement.
// Once a turn ends, keep only recent snapshots that fit the idle budget.
func (r *Runtime) idleState(session protocol.SessionID) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	elem := r.stateIndex[session]
	if elem == nil {
		return
	}
	current := elem.Value.(cachedAgentState)
	current.idle = true
	elem.Value = current
	remaining := uint64(maxIdleHistoryBytes)
	for e := r.stateLRU.Front(); e != nil; {
		next := e.Next()
		entry := e.Value.(cachedAgentState)
		if entry.idle {
			cost := entry.state.ReplayBytes()
			if cost > remaining {
				r.stateLRU.Remove(e)
				delete(r.stateIndex, entry.session)
			} else {
				remaining -= cost
			}
		}
		e = next
	}
}

func (r *Runtime) cachedState(session protocol.SessionID) store.AgentState {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if elem, ok := r.stateIndex[session]; ok {
		r.stateLRU.MoveToFront(elem)
		return elem.Value.(cachedAgentState).state
	}
	return store.AgentState{}
}

func (r *Runtime) storeState(session protocol.SessionID, state store.AgentState) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if r.ctx.Err() != nil {
		return
	}
	if r.stateIndex == nil {
		r.stateIndex = map[protocol.SessionID]*list.Element{}
	}
	if elem, ok := r.stateIndex[session]; ok {
		elem.Value = cachedAgentState{session: session, state: state}
		r.stateLRU.MoveToFront(elem)
		return
	}
	if len(r.stateIndex) >= maxCachedAgentStates {
		if back := r.stateLRU.Back(); back != nil {
			r.stateLRU.Remove(back)
			delete(r.stateIndex, back.Value.(cachedAgentState).session)
		}
	}
	elem := r.stateLRU.PushFront(cachedAgentState{session: session, state: state})
	r.stateIndex[session] = elem
}

func (r *Runtime) load(ctx context.Context, session protocol.SessionID) (store.AgentState, error) {
	return r.reload(ctx, session, r.cachedState(session))
}

// reload decodes appended records without materializing their binary payloads.
// The replay view shares unchanged records and keeps earlier snapshots read-only.
func (r *Runtime) reload(ctx context.Context, session protocol.SessionID, previous store.AgentState) (store.AgentState, error) {
	var state store.AgentState
	err := r.db.Read(ctx, func(db *sql.Conn) error {
		var err error
		state, err = store.ExtendAgentReplayState(ctx, db, session, previous)
		return err
	})
	if err == nil {
		r.storeState(session, state)
	}
	return state, err
}

func (r *Runtime) save(ctx context.Context, session protocol.SessionID, records ...canonical.Record) error {
	return r.saveWithProvider(ctx, session, nil, records...)
}

func (r *Runtime) saveWithProvider(ctx context.Context, session protocol.SessionID, provider *protocol.ConversationProvider, records ...canonical.Record) error {
	if len(records) == 0 {
		return nil
	}
	unlock := r.LockPublication()
	defer unlock()
	var entries []protocol.ConversationEntry
	var queue *protocol.ConversationQueue
	err := r.db.Write(ctx, func(db *sql.Conn) error {
		entries = nil
		queue = nil
		var changes []protocol.Event
		input := false
		for _, record := range records {
			r.captureCorePresentation(&record)
			entry, events, err := store.AppendCanonicalWithProvider(ctx, db, session, record, provider)
			if err != nil {
				return err
			}
			entries = append(entries, entry)
			changes = append(changes, events...)
			input = input || record.Provenance.Author == "user"
		}
		if input {
			current, err := store.ReadQueue(ctx, db, session)
			if err != nil {
				return err
			}
			queue = &current
		}
		_, err := store.RecordEvents(ctx, db, r.node, changes)
		return err
	})
	if err != nil {
		return err
	}
	r.publish()
	turns := make([]protocol.TurnID, len(entries))
	for i, entry := range entries {
		turns[i] = entry.Turn
		runtime := records[i].Metadata.Runtime
		if records[i].Kind != "compaction" && runtime != nil && !runtime.UserVisible {
			r.feed.Publish(session, protocol.ConversationChange{Kind: "hidden", Data: protocol.ConversationChangeHiddenPayload{Turn: entry.Turn, ID: entry.ID}})
		} else {
			r.feed.Publish(session, protocol.ConversationChange{Kind: "entry", Data: entry})
		}
	}
	if queue != nil {
		r.feed.Publish(session, protocol.ConversationChange{Kind: "queue", Data: *queue})
	}
	r.refreshStatisticsForTurnsCommitted(session, turns, true)
	return nil
}

func (r *Runtime) guidance(x *execution) (bool, error) {
	ctx := x.ctx
	r.mu.Lock()
	noLocalSteer := len(x.queuedSteer) == 0 && !x.directSteer
	r.mu.Unlock()
	if noLocalSteer {
		var has bool
		err := r.db.Read(ctx, func(db *sql.Conn) error {
			var err error
			has, err = store.HasPendingGuidance(ctx, db, x.inv.Run.Turn)
			return err
		})
		if err != nil {
			return false, err
		}
		if !has {
			return false, nil
		}
	}
	unlock := r.LockPublication()
	defer unlock()
	r.mu.Lock()
	selected := slices.Clone(x.queuedSteer)
	r.mu.Unlock()
	var entries []protocol.ConversationEntry
	err := r.db.Write(ctx, func(db *sql.Conn) error {
		values, changes, err := store.TakeGuidance(ctx, db, x.inv.Run.Turn, selected...)
		if err != nil {
			return err
		}
		for _, value := range values {
			record := inputRecord(value.Turn.ID, value.Message, r)
			runtime := canonical.DefaultRuntime()
			runtime.Steer = true
			record.Metadata.Runtime = &runtime
			entry, events, err := store.AppendCanonical(ctx, db, x.inv.Session.ID, record)
			if err != nil {
				return err
			}
			entries = append(entries, entry)
			changes = append(changes, events...)
		}
		_, err = store.RecordEvents(ctx, db, r.node, changes)
		return err
	})
	if err == nil {
		r.mu.Lock()
		x.queuedSteer = nil
		x.directSteer = false
		r.mu.Unlock()
	}
	if err == nil && len(entries) > 0 {
		// A new question may need different evidence. Both foreground
		// waits and ordinary tool boundaries admit guidance here.
		x.resetExploration()
		r.publish()
		for _, entry := range entries {
			r.feed.Publish(x.inv.Session.ID, protocol.ConversationChange{Kind: "entry", Data: entry})
		}
		r.RefreshCommitted(x.inv.Session.ID)
	}
	return len(entries) > 0, err
}

func lastMessage(records []canonical.Record) *canonical.Message {
	if record := lastMessageRecord(records); record != nil {
		return record.Message()
	}
	return nil
}

func lastMessageRecord(records []canonical.Record) *canonical.Record {
	for i := len(records) - 1; i >= 0; i-- {
		if background := records[i].Background(); background != nil && background.Initial {
			return nil
		}
		if message := records[i].Message(); message != nil {
			if records[i].Metadata.Runtime == nil || records[i].Metadata.Runtime.AgentVisible || message.Error != nil {
				return &records[i]
			}
		}
	}
	return nil
}

func pending(records []canonical.Record) []canonical.ToolRequest {
	return pendingCalls(records, nil)
}

// When settling an interrupted turn, collect durable evidence that execution
// was possible. A reused call ID begins a new observation after its response.
func pendingCalls(records []canonical.Record, admitted map[string]bool) []canonical.ToolRequest {
	start := 0
	for i := len(records) - 1; i >= 0; i-- {
		if background := records[i].Background(); background != nil && background.Initial {
			start = i
			break
		}
		input := records[i].Metadata.Input
		if m := records[i].Message(); m != nil && m.Role == canonical.User && (records[i].Provenance.Author == "user" || input != nil && input.Source != nil && *input.Source == canonical.InputNotice) {
			start = i
			break
		}
	}
	var requests []*canonical.ToolRequest
	waiting := map[string][]int{}
	for i := start; i < len(records); i++ {
		if admitted != nil && records[i].Kind == "operation" {
			op, ok := records[i].Data.(*canonical.Operation)
			if !ok {
				if v, ok := records[i].Data.(canonical.Operation); ok {
					op = &v
				}
			}
			if op != nil && op.Kind == "tool_meta" {
				if meta, ok := op.Data.(*canonical.ToolMeta); ok && len(waiting[meta.Call]) > 0 {
					var mark map[string]json.RawMessage
					if json.Unmarshal(meta.Patch, &mark) == nil && string(mark[canonical.ExecutableKey]) == "true" {
						admitted[meta.Call] = true
					}
				}
			}
		}
		if m := records[i].Message(); m != nil {
			for _, block := range m.Content {
				switch value := block.Data.(type) {
				case *canonical.ToolRequest:
					if len(waiting[value.ID]) == 0 {
						delete(admitted, value.ID)
					}
					waiting[value.ID] = append(waiting[value.ID], len(requests))
					requests = append(requests, value)
				case *canonical.ToolResponse:
					if matches := waiting[value.ID]; len(matches) > 0 {
						requests[matches[0]] = nil
						waiting[value.ID] = matches[1:]
					}
				}
			}
		}
	}
	var calls []canonical.ToolRequest
	for _, request := range requests {
		if request == nil {
			continue
		}
		if !externalToolCall(*request) {
			calls = append(calls, *request)
		}
	}
	return calls
}

func externalToolCall(call canonical.ToolRequest) bool {
	if len(call.ToolMeta) == 0 {
		return false
	}
	var meta map[string]json.RawMessage
	_ = json.Unmarshal(call.ToolMeta, &meta)
	return string(meta[canonical.ExternalDispatchKey]) == "true"
}
