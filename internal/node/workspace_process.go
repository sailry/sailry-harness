package node

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) turnHooks(ctx context.Context, inv *store.AgentInvocation) *hooks.Binding {
	if node.modules.DisableManagementRoutes || store.DiscussionOnly(inv.Session) {
		return nil
	}
	var project protocol.ProjectID
	if inv.Worktree.Project != nil {
		project = *inv.Worktree.Project
	}
	return hooks.New(hooks.Capture{Node: node.ID(), Project: project, Worktree: inv.Run.Worktree, Session: inv.Session.ID, Turn: inv.Run.Turn, Cwd: inv.Worktree.Path, Settings: inv.Hooks, Admitted: inv.Run.Kind == protocol.ConversationRunKindTask && inv.Turn.Config.Mode != protocol.WorkModePlan, Stop: ctx,
		Claim: func(ctx context.Context, turn protocol.TurnID, phase protocol.HooksPhase, ordinal uint64) error {
			return node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error { return store.ClaimHook(ctx, db, turn, phase, ordinal) })
		},
		Finish: func(ctx context.Context, turn protocol.TurnID, phase protocol.HooksPhase, ordinal uint64, outcome protocol.ProcessOutcome, err error) error {
			return node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error { return store.FinishHook(ctx, db, turn, phase, ordinal, outcome, err) })
		},
		Launch: func(ctx context.Context, command string, timeout uint64, environment map[string]string, stdin string) (protocol.ProcessCompletion, error) {
			return node.processes.Execute(ctx, process.Launch{ID: protocol.NewRequestID(), Session: inv.Session.ID, Turn: inv.Run.Turn, Worktree: inv.Run.Worktree, Root: inv.Worktree.Path, Profile: node.profile.Ownership.Path, Command: command, Access: protocol.ProcessAccessWorkspace, TimeoutMs: timeout, Environment: environment, Stdin: stdin})
		},
	})
}
func (node *Node) workspaceProcess(ctx context.Context, caller protocol.NodeID, request protocol.Request, effect *workspaceCompletion) (protocol.Output, error) {
	switch input := request.Command.Data.(type) {
	case *protocol.CommandRunCommandPayload:
		return node.launchWorkspaceCommand(ctx, caller, request, *input, effect)
	case *protocol.CommandListCommandsPayload:
		if err := node.requireWorkspaceSession(ctx, input.Session); err != nil {
			return protocol.Output{}, err
		}
		for _, command := range node.processes.List(input.Session) {
			if command.Status.Kind == "failed" {
				node.processes.ReconcileFinished(ctx, input.Session, command.ID)
			}
		}
		return protocol.Output{Kind: "commands", Data: node.processes.List(input.Session)}, nil
	case *protocol.CommandReadCommandPayload:
		until := ""
		if input.Until != nil {
			until = *input.Until
		}
		wait, err := node.processes.Wait(ctx, input.Session, input.ID, input.WaitMs, until)
		if err != nil {
			return protocol.Output{}, err
		}
		node.processes.ReconcileFinished(ctx, input.Session, input.ID)
		value, err := node.processes.Read(input.Session, input.ID)
		value.Wait = wait
		return protocol.Output{Kind: "command_output", Data: value}, err
	case *protocol.CommandReadCommandPagePayload:
		until := ""
		if input.Until != nil {
			until = *input.Until
		}
		wait, err := node.processes.Wait(ctx, input.Session, input.ID, input.WaitMs, until)
		if err != nil {
			return protocol.Output{}, err
		}
		node.processes.ReconcileFinished(ctx, input.Session, input.ID)
		value, err := node.processes.Page(input.Session, input.ID, input.Stream, input.Offset, input.Limit)
		value.Wait = wait
		return protocol.Output{Kind: "command_output_page", Data: value}, err
	case *protocol.CommandStopCommandPayload:
		value, err := node.processes.Stop(input.Session, input.ID, effect.commandControl)
		return protocol.Output{Kind: "command_output", Data: value}, err
	case *protocol.CommandStopCommandsPayload:
		return protocol.Output{Kind: "commands", Data: node.processes.StopAll(input.Session)}, nil
	case *protocol.CommandWriteCommandPayload:
		value, err := node.processes.Write(input.Session, input.ID, input.Input, effect.commandControl)
		return protocol.Output{Kind: "command_input_accepted", Data: protocol.OutputCommandInputAcceptedPayload{ID: input.ID, Bytes: value}}, err
	}
	return protocol.Output{}, errors.New("process command required")
}
func (node *Node) requireWorkspaceSession(ctx context.Context, id protocol.SessionID) error {
	return node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error { _, err := store.ReadSession(ctx, db, id); return err })
}
func (node *Node) launchWorkspaceCommand(ctx context.Context, caller protocol.NodeID, request protocol.Request, input protocol.CommandRunCommandPayload, effect *workspaceCompletion) (protocol.Output, error) {
	var run protocol.ConversationRun
	var root string
	var attachments []protocol.Attachment
	var planMode bool
	followUp := input.FollowUp
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		run, err = store.ReadAgentRun(ctx, db, input.Turn)
		if err != nil {
			return err
		}
		if run.Status != protocol.ConversationStatusRunning || run.Kind != protocol.ConversationRunKindTask {
			return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "task turn is not running"}
		}
		if discussion, err := store.IsRestrictedDiscussionTurn(ctx, db, input.Turn); err != nil {
			return err
		} else if discussion {
			return permissionDenied()
		}
		planMode, err = store.TurnIsPlanMode(ctx, db, input.Turn)
		if err != nil {
			return err
		}
		if input.FollowUp || !input.Background {
			allowed, err := store.CommandFollowUpAllowed(ctx, db, run.Session)
			if err != nil {
				return err
			}
			if input.FollowUp && !allowed {
				return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "delegated commands do not support automatic follow-up; read the result before returning to the parent"}
			}
			followUp = allowed
		}
		root, err = store.ReadWorkspaceRoot(ctx, db, run.Worktree, false)
		if err != nil {
			return err
		}
		seen := map[protocol.AttachmentID]bool{}
		for _, id := range input.Attachments {
			if seen[id] {
				return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "duplicate command attachment"}
			}
			seen[id] = true
			value, err := store.ResolveTurnAttachment(ctx, db, input.Turn, id)
			if err != nil {
				return err
			}
			attachments = append(attachments, value)
		}
		return nil
	})
	if err != nil {
		return protocol.Output{}, err
	}
	root, err = node.workspaceRoot(ctx, run.Worktree, false)
	if err != nil {
		return protocol.Output{}, err
	}
	if input.Description != nil && (strings.TrimSpace(*input.Description) == "" || strings.ContainsRune(*input.Description, 0)) {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid command description"}
	}
	launch := process.Launch{ID: request.ID, Session: run.Session, Turn: input.Turn, Worktree: run.Worktree, Root: root, Profile: node.profile.Ownership.Path, Command: input.Command, Access: input.Access, Cwd: input.Cwd, TimeoutMs: input.TimeoutMs, Pty: input.Pty, Background: input.Background, FollowUp: followUp, Service: input.Service, ReadOnly: planMode}
	if err = launch.Validate(); err != nil {
		return protocol.Output{}, err
	}
	if len(attachments) > 0 {
		launch.Inputs, launch.Release, err = node.transfers.StageInputs(ctx, attachments)
		if err != nil {
			return protocol.Output{}, err
		}
	}
	python, err := node.agent.CommandPython(ctx, input.Turn)
	if err != nil {
		if launch.Release != nil {
			launch.Release()
		}
		return protocol.Output{}, err
	}
	if python != nil {
		launch.Environment = python.Variables()
		release := launch.Release
		launch.Release = func() {
			_ = python.Close()
			if release != nil {
				release()
			}
		}
	}
	if prepare := node.workspace.PrepareProcess; prepare != nil && launch.Access == protocol.ProcessAccessUnrestricted && !planMode {
		var directory string
		directory, err = launch.Directory()
		if err == nil {
			launch.Binding, err = prepare(ctx, directory, launch.Command)
		}
		if err != nil {
			if launch.Release != nil {
				launch.Release()
			}
			return protocol.Output{}, err
		}
		if launch.Binding != nil && launch.Binding.Close != nil {
			closeBinding, release := launch.Binding.Close, launch.Release
			launch.Release = func() {
				closeBinding()
				if release != nil {
					release()
				}
			}
		}
	}
	if launch.Release != nil {
		release := launch.Release
		var once sync.Once
		launch.Release = func() { once.Do(release) }
	}
	operation, finishOperation, ok := node.agent.BeginOperation(input.Turn)
	if !ok {
		if launch.Release != nil {
			launch.Release()
		}
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "turn is no longer running"}
	}
	effect.release = finishOperation
	if err := operation.Err(); err != nil {
		if launch.Release != nil {
			launch.Release()
		}
		return protocol.Output{}, err
	}
	if planMode {
		// Recheck at launch: a setting change can revoke consent, never
		// convert the approved workspace command into an unrestricted one.
		err = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			sandbox, err := store.ReadSandboxSettings(ctx, db)
			if err != nil {
				return err
			}
			return store.CheckPlanRunCommand(input, process.SandboxSupported(), sandbox.Enabled)
		})
		if err != nil {
			if launch.Release != nil {
				launch.Release()
			}
			return protocol.Output{}, err
		}
	}
	gate := make(chan struct{})
	launch.CompletionGate = gate
	effect.after = func() { close(gate) }
	if input.Background {
		value, err := node.startTurnCommand(operation, launch)
		if err != nil && launch.Release != nil {
			launch.Release()
		}
		if err == nil {
			effect.external = true
			effect.commit = func(ctx context.Context, db *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
				changes, err := store.RegisterCommand(ctx, db, request, time.Now())
				return out, changes, err
			}
		}
		return protocol.Output{Kind: "command_started", Data: value}, err
	}
	foreground := engine.ForegroundToolContext(ctx, operation)
	var output protocol.Output
	var timedOut bool
	if planMode {
		var result protocol.ProcessCompletion
		result, err = node.processes.Execute(foreground, launch)
		output = protocol.Output{Kind: "command_result", Data: result}
	} else {
		promotion, release := node.commandPromotion(foreground, input.Turn)
		defer release()
		output, timedOut, err = node.processes.ExecutePromotable(foreground, launch, promotion)
	}
	effect.timedOut = timedOut
	if result, ok := output.Data.(protocol.ProcessCompletion); ok && engine.Steered(foreground) {
		if errors.Is(err, context.Canceled) {
			err = nil
		}
		if err == nil && (result.Outcome.Kind == "cancelled" || result.Outcome.Kind == "") {
			result.Outcome = protocol.ProcessOutcome{Kind: "unknown", Data: "Queued guidance interrupted the command. Inspect the original command before retrying."}
			output.Data = result
		}
	}
	if err != nil && launch.Release != nil {
		launch.Release()
	}
	if err == nil && output.Kind == "command_started" {
		effect.external = true
		effect.commit = func(ctx context.Context, db *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
			changes, err := store.RegisterPromotedCommand(ctx, db, request, time.Now())
			return out, changes, err
		}
	}
	return output, err

}

// startTurnCommand starts a background command for an operation of a running
// turn. A stop of that turn cancels the operation before the Node stops the
// session's commands, so a command started after that scan sees the
// cancellation here and is stopped the same way; its receipt is held as stopped.
func (node *Node) startTurnCommand(operation context.Context, launch process.Launch) (protocol.ProcessInfo, error) {
	value, err := node.processes.Start(launch)
	if err == nil && operation.Err() != nil && !launch.Service {
		_, _ = node.processes.Stop(launch.Session, launch.ID, nil)
	}
	return value, err
}

func (node *Node) activeWorkspaceCommands(ctx context.Context, worktree protocol.WorktreeID) bool {
	var snapshot protocol.Snapshot
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		snapshot, err = store.Snapshot(ctx, db, node.ID())
		return err
	})
	if err != nil {
		return true
	}
	for _, session := range snapshot.Sessions {
		if session.Worktree != worktree {
			continue
		}
		for _, command := range node.processes.List(session.ID) {
			if command.Status.Kind == "running" || command.Status.Kind == "stopping" {
				return true
			}
		}
	}
	return false
}

func (node *Node) commandPromotion(ctx context.Context, turn protocol.TurnID) (<-chan struct{}, func()) {
	owner, cancel := context.WithCancel(ctx)
	ready := make(chan struct{})
	done := make(chan struct{})
	signal := node.agent.GuidanceSignal(turn)
	delay := node.processAfter(30 * time.Second)
	go func() {
		defer close(done)
		select {
		case <-owner.Done():
			return
		case <-delay:
		}
		for {
			var pending bool
			err := node.profile.Store.Node.Read(owner, func(db *sql.Conn) error {
				return db.QueryRowContext(owner, "SELECT EXISTS(SELECT 1 FROM agent_pending WHERE recipient=?1)", turn.String()).Scan(&pending)
			})
			if err != nil {
				return
			}
			if pending {
				close(ready)
				return
			}
			select {
			case <-owner.Done():
				return
			case <-signal:
			}
		}
	}()
	return ready, func() { cancel(); <-done }
}
