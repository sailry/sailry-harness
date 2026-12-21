package node

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/link"
	dispatcher "github.com/sailry/sailry-harness/internal/node/dispatch"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	defaultWakeWorkers = 4
	defaultWakeTimeout = 60 * time.Second
)

type dispatchControls struct {
	clock       clockwork.Clock
	wake        chan struct{}
	wakeSlots   chan struct{}
	wakeTimeout time.Duration
	// Only the serial runner tick reads and changes per-user recovery state.
	users map[protocol.UserID]dispatchUserState
}

type dispatchUserState struct {
	recovered bool
	after     int64
	retryMs   int64
}

func newDispatchControls(clock clockwork.Clock) *dispatchControls {
	if clock == nil {
		clock = clockwork.NewRealClock()
	}
	return &dispatchControls{
		clock:       clock,
		wake:        make(chan struct{}, 1),
		wakeSlots:   make(chan struct{}, defaultWakeWorkers),
		wakeTimeout: defaultWakeTimeout,
	}
}

func (node *Node) startDispatch() {
	if node.dispatch == nil {
		node.dispatch = newDispatchControls(nil)
	}
	runner := dispatcher.Runner{
		Clock: node.dispatch.clock, Wake: node.dispatch.wake, Tick: node.dispatchTick,
		Execute: node.executeDispatchCallback, Finished: node.finishDispatch,
		Report: func(err error) { _, _ = fmt.Fprintln(os.Stderr, "dispatch service failed: "+err.Error()) },
	}
	node.work.Add(1)
	go func() {
		defer node.work.Done()
		runner.Serve(node.ctx)
	}()
}

func (node *Node) wakeDispatch() {
	if node.dispatch == nil {
		return
	}
	select {
	case node.dispatch.wake <- struct{}{}:
	default:
	}
}

// CheckSchedules makes the runner read the wall clock now. The application
// calls it when the system wakes; without that signal the runner's own
// recheck finds a fire that became due during sleep.
func (node *Node) CheckSchedules() { node.wakeDispatch() }

func (node *Node) dispatchTick(ctx context.Context, recovering bool) (dispatcher.Batch, error) {
	batch := dispatcher.Batch{Work: []dispatcher.Work{}}
	var users []protocol.User
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		users, err = store.ListUsers(ctx, db)
		return err
	}); err != nil {
		return batch, err
	}
	if node.dispatch.users == nil {
		node.dispatch.users = map[protocol.UserID]dispatchUserState{}
	}
	now := node.dispatch.clock.Now().UnixMilli()
	next := func(timestamp int64) {
		if batch.NextMs == nil || timestamp < *batch.NextMs {
			batch.NextMs = &timestamp
		}
	}
	changed := false
	for _, user := range users {
		if user.State != "active" {
			continue
		}
		state := node.dispatch.users[user.ID]
		if state.retryMs > now {
			next(state.retryMs)
			continue
		}
		owner := node.pluginContext(store.WithUser(ctx, user))
		var current dispatcher.Batch
		var events []protocol.Event
		page := store.DispatchTickState{Recovering: recovering || !state.recovered, After: state.after}
		var record time.Duration
		err := node.profile.Store.Node.Write(owner, func(db *sql.Conn) error {
			var err error
			current, events, err = page.Page(owner, db, node.ID(), now)
			if err != nil {
				return err
			}
			start := time.Now()
			_, err = store.RecordEvents(owner, db, node.ID(), events)
			record = time.Since(start)
			return err
		})
		if elapsed := page.Recovery + page.Due + page.Claim + page.Next + record; elapsed >= time.Second {
			logging.Emit(slog.LevelInfo, slog.String("area", "dispatch"), slog.String("operation", "slow_dispatch_tick"), slog.Int64("duration_us", elapsed.Microseconds()),
				slog.String("detail", fmt.Sprintf("recovery_us=%d due_us=%d claim_us=%d next_us=%d record_us=%d work=%d events=%d", page.Recovery.Microseconds(), page.Due.Microseconds(), page.Claim.Microseconds(), page.Next.Microseconds(), record.Microseconds(), len(current.Work), len(events))))
		}
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("Dispatch user check failed", "user", user.ID.String(), "error", err)
			}
			// Match the runner's error retry cadence without withholding work
			// already committed for other users or spinning on a damaged record.
			state.retryMs = now + time.Second.Milliseconds()
			node.dispatch.users[user.ID] = state
			next(state.retryMs)
			continue
		}
		state = dispatchUserState{recovered: !page.Recovering}
		if page.Recovering {
			state.after = page.After
		}
		node.dispatch.users[user.ID] = state
		changed = changed || len(events) != 0
		batch.Work = append(batch.Work, current.Work...)
		batch.Pending = batch.Pending || current.Pending
		if current.NextMs != nil {
			next(*current.NextMs)
		}
	}
	if changed {
		node.publish()
	}
	return batch, nil
}

func (node *Node) finishDispatch(ctx context.Context, job protocol.JobID, attempt int, result error) error {
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := store.DispatchJobContext(ctx, db, job)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ctx = node.pluginContext(owner)
		changes, err := store.FinishDispatchAttempt(ctx, db, job, attempt, result, node.dispatch.clock.Now().UnixMilli())
		if err != nil {
			return err
		}
		_, err = store.RecordEvents(ctx, db, node.ID(), changes)
		return err
	})
	if err == nil {
		node.publish()
		node.wakeDispatch()
	}
	return err
}

func (node *Node) executeDispatchCallback(ctx context.Context, work dispatcher.Work) error {
	if work.Wake != nil {
		return node.executeWakeCallback(ctx, work)
	}
	if work.User.ID == (protocol.UserID{}) || work.StorageUser == (protocol.UserID{}) {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "scheduled operation has no user capture"}
	}
	ctx = node.pluginContext(store.WithCapturedUser(store.WithUser(ctx, work.User), work.StorageUser))
	// Existing reminder schedules created by the retired reminders plugin saved
	// a call_plugin("notify") callback. Route those seamlessly to the native
	// deliver_reminder handler when reminders runs natively.
	if work.Request.Plugin != nil && work.Request.Plugin.Package.Name == store.NativeRemindersNamespace &&
		work.Request.Command.Kind == "call_plugin" && node.modules.CommandHandlerFor("deliver_reminder") != nil {
		if call, ok := dispatchPayload[protocol.CommandCallPluginPayload](work.Request.Command.Data); ok && call.Handler == "notify" {
			if store.IsNativeStorageReference(work.Request.Plugin.Package) || node.hasReplacedPlugin(work.Request.Plugin.Package.Name, work.Request.Plugin.Package.Digest) {
				work.Request.Command = protocol.Command{
					Kind: "deliver_reminder",
					Data: &protocol.CommandDeliverReminderPayload{Input: call.Input},
				}
				work.Request.Plugin = nil
			}
		}
	}
	output, err := node.dispatchCallbackResult(ctx, work.Request)
	if err != nil || work.Completion == protocol.DispatchCompletionCommand {
		return err
	}
	turn, ok := dispatchPayload[protocol.QueuedTurn](output.Data)
	if output.Kind != "queued_turn" || !ok {
		return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "turn callback did not admit a turn"}
	}
	return node.waitDispatchTurn(ctx, turn)
}

func (node *Node) dispatchCallbackResult(ctx context.Context, request protocol.Request) (protocol.Output, error) {
	accepted, err := node.dispatchCaptured(ctx, node.ID(), request)
	if err != nil {
		return protocol.Output{}, err
	}
	select {
	case response, open := <-accepted.Completion:
		if open {
			if response.Fault != nil {
				return protocol.Output{}, response.Fault
			}
			return response.Output, nil
		}
	case <-ctx.Done():
		if !accepted.Receipt.Durable {
			return protocol.Output{}, ctx.Err()
		}
	}
	return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "callback result was not received; inspect the same request before retrying"}
}

func (node *Node) waitDispatchTurn(ctx context.Context, turn protocol.QueuedTurn) error {
	for ctx.Err() == nil {
		stream, err := node.subscribeConversation(ctx, turn.Session)
		if err != nil {
			return err
		}
		finished, result := node.observeDispatchTurn(ctx, stream, turn)
		_ = stream.Close()
		if finished {
			return result
		}
	}
	return ctx.Err()
}

func (node *Node) observeDispatchTurn(ctx context.Context, stream link.Subscription, turn protocol.QueuedTurn) (bool, error) {
	for {
		update, err := stream.Next(ctx)
		if err != nil {
			return true, err
		}
		var run *protocol.ConversationRun
		switch update.Kind {
		case "conversation_snapshot":
			snapshot, ok := dispatchPayload[protocol.ConversationSnapshot](update.Data)
			if !ok {
				return true, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected task state"}
			}
			for _, current := range snapshot.Page.Runs {
				if current.Turn == turn.ID {
					run = &current
					break
				}
			}
			if run == nil {
				request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "read_turn", Data: protocol.CommandReadTurnPayload{
					Session: turn.Session, Turn: turn.ID, ExpectedRevision: snapshot.Page.Revision, Limit: 1,
				}})
				output, err := node.dispatchCallbackResult(ctx, request)
				if err != nil {
					var failure *protocol.Fault
					if errors.As(err, &failure) && failure.Code == protocol.ErrorCodeRevisionConflict {
						return false, nil
					}
					return true, err
				}
				history, ok := dispatchPayload[protocol.ConversationTurnHistory](output.Data)
				if output.Kind != "turn_history" || !ok {
					return true, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected task state"}
				}
				run = &history.Run
			}
		case "conversation_frame":
			frame, ok := dispatchPayload[protocol.ConversationFrame](update.Data)
			if ok && frame.Change.Kind == "run" {
				current, ok := dispatchPayload[protocol.ConversationRun](frame.Change.Data)
				if ok && current.Turn == turn.ID {
					run = &current
				}
			}
		case "reset_required":
			return false, nil
		}
		if run != nil {
			if finished, result := dispatcher.TurnResult(*run); finished {
				return true, result
			}
		}
	}
}

func (node *Node) wakeProviderFor(namespace string) (moduleapi.Module, moduleapi.WakeProvider, bool) {
	for _, mod := range node.modules.Modules {
		if provider, ok := mod.(moduleapi.WakeProvider); ok && provider.WakeNamespace() == namespace {
			return mod, provider, true
		}
	}
	return nil, nil, false
}

func (node *Node) executeWakeCallback(ctx context.Context, work dispatcher.Work) error {
	if work.User.ID == (protocol.UserID{}) || work.StorageUser == (protocol.UserID{}) {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "scheduled operation has no user capture"}
	}
	if node.dispatch != nil && node.dispatch.wakeSlots != nil {
		select {
		case node.dispatch.wakeSlots <- struct{}{}:
			defer func() { <-node.dispatch.wakeSlots }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	mod, provider, ok := node.wakeProviderFor(work.Wake.Namespace)
	if !ok {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "wake module is not registered"}
	}
	timeout := defaultWakeTimeout
	if node.dispatch != nil && node.dispatch.wakeTimeout > 0 {
		timeout = node.dispatch.wakeTimeout
	}
	host := node.moduleHostFor(mod)
	wakeCtx := node.pluginContext(store.WithCapturedUser(store.WithUser(ctx, work.User), work.StorageUser))
	wakeCtx = moduleapi.WithCallEnvironment(wakeCtx, host, "")
	wakeCtx, cancel := context.WithTimeout(wakeCtx, timeout)
	defer cancel()
	event := moduleapi.WakeEvent{
		ID:          work.Wake.EventID,
		Topic:       work.Wake.Topic,
		Payload:     bytes.Clone(work.Wake.Payload),
		Schedule:    work.Wake.Schedule,
		ScheduledMs: work.Wake.ScheduledMs,
		Attempt:     work.Wake.Attempt,
	}
	return provider.OnWake(wakeCtx, host, event)
}

func dispatchPayload[Value any](input any) (Value, bool) {
	switch value := input.(type) {
	case Value:
		return value, true
	case *Value:
		if value != nil {
			return *value, true
		}
	}
	var empty Value
	return empty, false
}
