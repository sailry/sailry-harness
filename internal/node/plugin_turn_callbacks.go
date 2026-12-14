package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) notifyApprovalPending(ctx context.Context, inv *store.AgentInvocation, approval protocol.ConversationApproval, toolName string, arguments json.RawMessage) {
	if node == nil || inv == nil {
		return
	}
	userCtx := store.WithCapturedUser(store.WithUser(ctx, inv.User), inv.StorageUser)
	ev := moduleapi.ApprovalPendingEvent{
		Session:   approval.Session,
		Turn:      approval.Turn,
		Approval:  approval,
		Tool:      toolName,
		Arguments: append(json.RawMessage(nil), arguments...),
	}
	for _, m := range node.modules.Modules {
		if obs, ok := m.(moduleapi.ApprovalPendingObserver); ok {
			obs.OnApprovalPending(userCtx, node.moduleHostFor(m), ev)
		}
	}
}

func (node *Node) turnCompletion(ctx context.Context, inv *store.AgentInvocation) engine.TurnCompletion {
	var observers []struct {
		mod moduleapi.Module
		obs moduleapi.TurnCompletionObserver
	}
	discussion := store.DiscussionOnly(inv.Session)
	for _, m := range node.modules.Modules {
		if discussion && (inv.Run.TurnOrigin == nil || inv.Run.TurnOrigin.Module != m.ID()) {
			continue
		}
		if obs, ok := m.(moduleapi.TurnCompletionObserver); ok {
			observers = append(observers, struct {
				mod moduleapi.Module
				obs moduleapi.TurnCompletionObserver
			}{m, obs})
		}
	}
	trackProjectTask := inv.ProjectTask != nil && !discussion
	publish := !discussion && node.domainEvents.HasListeners(moduleapi.EventTurnCompleted)
	shouldObserve := len(observers) > 0 || trackProjectTask || publish
	notifyModules := func(obsCtx context.Context, run protocol.ConversationRun) {
		if !shouldObserve {
			return
		}
		userCtx := store.WithCapturedUser(store.WithUser(obsCtx, inv.User), inv.StorageUser)
		replyText := node.readTurnFinalReply(userCtx, inv.Session.ID, run.Turn)
		if trackProjectTask && run.Status == protocol.ConversationStatusCompleted {
			node.completeProjectTaskTurn(userCtx, inv, run, replyText)
		} else if trackProjectTask && run.Status == protocol.ConversationStatusFailed {
			var work protocol.ProjectTaskWorkPage
			err := node.profile.Store.Node.Read(userCtx, func(db *sql.Conn) (err error) {
				work, err = store.ListProjectTaskWork(userCtx, db, protocol.ListProjectTaskWorkInput{Task: &inv.ProjectTask.ID}, nil)
				return err
			})
			if err == nil && len(work.Tasks) == 1 {
				report := work.Tasks[0]
				if report.State == protocol.ProjectTaskWorkFailed && report.ReportTurn != nil && *report.ReportTurn == run.Turn {
					node.notifyProjectTaskWorkReported(userCtx, report)
				}
			}
		}
		if len(observers) == 0 && !publish {
			return
		}
		errMsg := ""
		if run.Error != nil {
			errMsg = strings.TrimSpace(run.Error.Message)
			if errMsg == "" {
				errMsg = string(run.Error.Code)
			}
		}
		ev := moduleapi.TurnCompletionEvent{
			Session:   inv.Session.ID,
			Turn:      run.Turn,
			Status:    run.Status,
			ReplyText: replyText,
			Error:     errMsg,
		}
		if origin := inv.Run.TurnOrigin; origin != nil {
			ev.OriginModule, ev.OriginLabel = origin.Module, origin.Label
		}
		for _, entry := range observers {
			entry.obs.OnTurnCompleted(userCtx, node.moduleHostFor(entry.mod), ev)
		}
		if publish {
			_ = node.domainEvents.Emit(userCtx, moduleapi.EventTurnCompleted, ev)
		}
	}
	if discussion || len(inv.Turn.Plugins) == 0 {
		if !shouldObserve {
			return engine.TurnCompletion{}
		}
		return engine.TurnCompletion{
			Observe: func(obsCtx context.Context, run protocol.ConversationRun, _ engine.TurnObservation) {
				notifyModules(obsCtx, run)
			},
		}
	}
	bind := func(packages []protocol.PluginInfo, alsoNotify bool) func(context.Context, protocol.ConversationRun, engine.TurnObservation) {
		if len(packages) == 0 && !alsoNotify {
			return nil
		}
		return func(ctx context.Context, run protocol.ConversationRun, observed engine.TurnObservation) {
			if len(packages) > 0 {
				node.afterTurn(ctx, inv, run, observed, packages)
			}
			if alsoNotify {
				notifyModules(ctx, run)
			}
		}
	}
	var settle, observe []protocol.PluginInfo
	ctx = store.WithCapturedUser(store.WithUser(ctx, inv.User), inv.StorageUser)
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		for _, reference := range inv.Turn.Plugins {
			info, err := store.ReadPluginVersion(ctx, db, reference)
			if err != nil || info.Extension == nil || info.Extension.Host == nil || info.Extension.Host.Turn == nil || info.Extension.Host.Turn.AfterTurn == nil {
				continue
			}
			if declaresContinuationSettlement(info) {
				settle = append(settle, info)
			} else {
				observe = append(observe, info)
			}
		}
		return nil
	}); err != nil {
		logging.Emit(slog.LevelWarn, slog.String("area", "plugins"), slog.String("phase", logging.Failed), slog.String("operation", "after_turn"), slog.String("exception", err.Error()))
		if shouldObserve {
			return engine.TurnCompletion{
				Observe: func(obsCtx context.Context, run protocol.ConversationRun, _ engine.TurnObservation) {
					notifyModules(obsCtx, run)
				},
			}
		}
		return engine.TurnCompletion{}
	}
	return engine.TurnCompletion{Settle: bind(settle, false), Observe: bind(observe, shouldObserve)}
}

func (node *Node) completeProjectTaskTurn(ctx context.Context, inv *store.AgentInvocation, run protocol.ConversationRun, replyText string) {
	if node == nil || inv == nil || inv.ProjectTask == nil {
		return
	}
	var value *protocol.ProjectTaskWork
	var changed bool
	commit := node.projectTaskDeliveryCommit(ctx, inv)
	release := node.agent.LockPublication()
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var events []protocol.Event
		var err error
		value, events, err = store.CompleteProjectTaskTurn(ctx, db, inv.Session.ID, run, replyText, commit, time.Now())
		if err != nil || len(events) == 0 || value == nil {
			return err
		}
		_, err = store.RecordEvents(ctx, db, node.ID(), events)
		changed = err == nil
		return err
	})
	release()
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("complete project task turn failed", "session", inv.Session.ID, "turn", run.Turn, "err", err)
		}
		return
	}
	if !changed || value == nil {
		return
	}
	obsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	handled := node.notifyProjectTaskWorkReported(obsCtx, *value)
	if !handled && value.State == protocol.ProjectTaskWorkSubmitted {
		release := node.agent.LockPublication()
		_ = node.profile.Store.Node.Write(obsCtx, func(db *sql.Conn) error {
			notices, err := store.ProjectTaskReportNotice(obsCtx, db, *value, time.Now())
			if err != nil || len(notices) == 0 {
				return err
			}
			_, err = store.RecordEvents(obsCtx, db, node.ID(), notices)
			return err
		})
		release()
	}
	node.publish()
}

func (node *Node) readTurnFinalReply(ctx context.Context, session protocol.SessionID, turn protocol.TurnID) string {
	var reply string
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		reply, err = store.ReadTurnReply(ctx, db, session, turn)
		return err
	}); err != nil && ctx.Err() == nil {
		slog.Warn("read turn final reply failed", "session", session, "turn", turn, "err", err)
	}
	return reply
}

// A callback that can enqueue a declared continuation settles before the
// successor starts. This orders callbacks; it grants no Node authority.
func declaresContinuationSettlement(info protocol.PluginInfo) bool {
	ext := info.Extension
	return ext != nil && ext.Host != nil && ext.Host.Turn != nil && ext.Host.Turn.AfterTurn != nil &&
		len(ext.ContinuationMarkers) != 0 && slices.Contains(ext.Actions, protocol.PluginActionControlConversation)
}

// afterTurn calls each selected captured package's after_turn handler for an ended
// main task turn. It is an ordinary plugin callback dispatched for the turn's
// caller, so the callback runtime's budget, deadline and cancellation apply
// and the handler holds exactly the package's declared authority.
//
// The input states the turn's facts so a package loop need not page history
// for them: its place in the session's order, how it ended, what started it,
// the tools the model called,
// the interactions that expired, its usage and the session's, the background
// work still running or waiting, and the automatic chain.
func (node *Node) afterTurn(ctx context.Context, inv *store.AgentInvocation, run protocol.ConversationRun, observed engine.TurnObservation, packages []protocol.PluginInfo) {
	ctx = store.WithCapturedUser(store.WithUser(ctx, inv.User), inv.StorageUser)
	var facts store.TurnFacts
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		facts, err = store.ReadTurnFacts(ctx, db, inv.Session.ID, run.Turn)
		return err
	}); err != nil {
		logging.Emit(slog.LevelWarn, slog.String("area", "plugins"), slog.String("phase", logging.Failed), slog.String("operation", "after_turn"),
			slog.String("session", inv.Session.ID.String()), slog.String("turn", run.Turn.String()), slog.String("exception", err.Error()))
		return
	}
	tools := map[string]int{}
	calls := 0
	for name, count := range observed.Tools {
		tools[name] = count
		calls += count
	}
	base := map[string]any{
		"turn": run.Turn, "sequence": run.Sequence, "status": run.Status, "automatic": run.Notice || run.Continuation != nil, "notice": run.Notice,
		"mode": inv.Turn.Config.Mode, "tool_calls": calls, "tools": tools, "expired": observed.Expired,
		"usage": facts.Usage, "session_usage": facts.SessionUsage,
		"background": map[string]int{"running": facts.Running, "pending": facts.Pending},
		"chain":      map[string]int{"count": facts.Chain.Count, "limit": facts.Chain.Limit},
	}
	if run.Error != nil {
		base["error"] = run.Error.Code
	}
	for _, info := range packages {
		reference := plugins.PackageReference(info)
		names := []string{}
		for _, tool := range info.Extension.Tools {
			names = append(names, plugins.ToolAlias(info.Summary.Name, tool.Name))
		}
		fields := maps.Clone(base)
		fields["names"] = names
		// A package sees only its own continuation; another package's is an
		// automatic turn like any other.
		if run.Continuation != nil && run.Continuation.Package.Name == info.Summary.Name {
			fields["continuation"] = map[string]any{"marker": run.Continuation.Kind}
		}
		input, err := json.Marshal(fields)
		if err != nil {
			continue
		}
		request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "call_plugin", Data: protocol.CommandCallPluginPayload{Handler: *info.Extension.Host.Turn.AfterTurn, Input: input}})
		request.Plugin = &protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "workspace"}, Package: reference, Worktree: new(inv.Run.Worktree), Session: new(inv.Session.ID)}
		var failure *protocol.Fault
		accepted, err := node.dispatchCaptured(ctx, inv.Caller, request)
		if err != nil {
			failure = &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: err.Error()}
			if value, ok := err.(*protocol.Fault); ok {
				failure = value
			}
		} else {
			select {
			case <-ctx.Done():
				return
			case result, open := <-accepted.Completion:
				if !open {
					failure = &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "turn callback completion is unknown"}
				} else {
					failure = result.Fault
				}
			}
		}
		// A package that was disabled, removed or changed since the turn
		// captured it simply has no callback any more.
		if failure == nil || failure.Code == protocol.ErrorCodeNotConfigured || failure.Code == protocol.ErrorCodeNotFound || failure.Code == protocol.ErrorCodeRevisionConflict {
			continue
		}
		logging.Emit(slog.LevelWarn, slog.String("area", "plugins"), slog.String("phase", logging.Failed), slog.String("operation", "after_turn"),
			slog.String("package", info.Summary.Name), slog.String("session", inv.Session.ID.String()), slog.String("turn", inv.Run.Turn.String()), slog.String("exception", failure.Message))
	}
}
