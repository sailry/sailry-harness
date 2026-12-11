package node

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use the running task's own workspace grant before publishing its delivery.
// A controller can receive the receipt long after the executor branch moves.
func (n *Node) projectTaskDeliveryCommit(ctx context.Context, inv *store.AgentInvocation) string {
	work := inv.ProjectTask
	if work == nil || !work.ManagedWorktree || work.Worktree != inv.Run.Worktree || work.Branch == "" {
		return ""
	}
	host := nodeModuleHost{node: n}
	out, err := host.RunWorkspaceOperation(ctx, inv, protocol.ToolOperationInspectGit, []byte(`{"fresh":true}`))
	if err != nil {
		return ""
	}
	status, ok := dispatchPayload[protocol.GitStatus](out.Data)
	if !ok {
		return ""
	}
	return status.CleanBranchCommit(work.Branch)
}

// Admission first resolves authorization, card binding and stable-ID replay.
// Only a new execution can request a checkout. Registration and queueing
// commit in the same transaction when the request re-enters admission.
func (n *Node) withTaskWorktree(ctx context.Context, input protocol.StartProjectTaskInput, run func(context.Context, error) (protocol.WorktreeID, error)) error {
	_, err := run(ctx, nil)
	need, ok := errors.AsType[*store.TaskWorktreeRequired](err)
	if !ok {
		return err
	}
	prepare := n.workspace.PrepareIsolatedWorktree
	if prepare == nil {
		_, err = run(ctx, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "this executor cannot create an isolated task worktree"})
		return err
	}
	if _, err := n.boundedProjectPath(need.Source.Project.Path); err != nil {
		_, err = run(ctx, err)
		return err
	}
	if _, err := n.boundedProjectPath(need.Source.Worktree.Path); err != nil {
		_, err = run(ctx, err)
		return err
	}
	id := protocol.NewWorktreeID()
	unlock := n.locks.roots(need.Source.Project.Path, need.Source.Worktree.Path)
	staged, prepareErr := prepare(ctx, need.Source, id, cmp.Or(strings.TrimSpace(input.Title), input.Message))
	unlock()
	if prepareErr != nil && ctx.Err() == nil {
		if _, ok := errors.AsType[*protocol.Fault](prepareErr); !ok {
			prepareErr = errors.Join(&protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "isolated task worktree could not be prepared"}, prepareErr)
		}
	}
	if prepareErr == nil {
		if staged.Discard == nil || staged.Path == "" || strings.TrimSpace(staged.Branch) == "" {
			prepareErr = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "workspace provider returned an incomplete isolated worktree"}
		} else {
			staged.Path, prepareErr = n.boundedProjectPath(staged.Path)
		}
	}
	tree := protocol.Worktree{ID: id, Project: &need.Source.Project.ID, Path: staged.Path}
	prepared := store.ProjectTaskIsolatedWorktree{Source: need.Source, Worktree: tree, Branch: staged.Branch}
	used, err := run(store.WithProjectTaskIsolatedWorktree(ctx, prepared), prepareErr)
	if staged.Discard == nil || used == id && err == nil {
		return err
	}
	// A lost commit acknowledgement may still have registered our checkout.
	// Re-read its exact identity before removing anything in that case.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	var exists bool
	check := n.profile.Store.Node.Read(cleanup, func(db *sql.Conn) error {
		return db.QueryRowContext(cleanup, "SELECT EXISTS(SELECT 1 FROM worktrees WHERE id=?)", id.String()).Scan(&exists)
	})
	if check != nil {
		return errors.Join(&protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "isolated worktree registration could not be confirmed"}, err, check)
	}
	if exists {
		return err
	}
	unlock = n.locks.roots(need.Source.Project.Path, need.Source.Worktree.Path)
	defer unlock()
	if discardErr := staged.Discard(cleanup); discardErr != nil {
		return errors.Join(&protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "unused isolated task worktree could not be removed"}, err, discardErr)
	}
	return err
}

// prepareSubagentWorktree provisions and registers an isolated Git worktree for
// a delegated child spawned with isolate=true.
func (n *Node) prepareSubagentWorktree(ctx context.Context, project protocol.ProjectID, sourceWorktree protocol.WorktreeID, label string) (engine.IsolatedWorktree, error) {
	prepare := n.workspace.PrepareIsolatedWorktree
	if prepare == nil {
		return engine.IsolatedWorktree{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "this executor cannot create an isolated subagent worktree"}
	}
	var source store.ProjectWorktree
	err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		source, err = store.ReadProjectWorktree(ctx, db, sourceWorktree)
		return err
	})
	if err != nil {
		return engine.IsolatedWorktree{}, err
	}
	if source.Project.ID != project {
		return engine.IsolatedWorktree{}, &protocol.Fault{Code: protocol.ErrorCodeWrongTarget, Message: "source worktree does not belong to the captured project"}
	}
	if _, err := n.boundedProjectPath(source.Project.Path); err != nil {
		return engine.IsolatedWorktree{}, err
	}
	if _, err := n.boundedProjectPath(source.Worktree.Path); err != nil {
		return engine.IsolatedWorktree{}, err
	}
	id := protocol.NewWorktreeID()
	unlock := n.locks.roots(source.Project.Path, source.Worktree.Path)
	staged, err := prepare(ctx, source, id, cmp.Or(strings.TrimSpace(label), "subagent"))
	unlock()
	if err != nil {
		return engine.IsolatedWorktree{}, err
	}
	if staged.Discard == nil || staged.Path == "" || strings.TrimSpace(staged.Branch) == "" {
		if staged.Discard != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			_ = staged.Discard(cleanup)
		}
		return engine.IsolatedWorktree{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "workspace provider returned an incomplete isolated worktree"}
	}
	stagedPath, err := n.boundedProjectPath(staged.Path)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = staged.Discard(cleanup)
		return engine.IsolatedWorktree{}, err
	}
	tree := protocol.Worktree{ID: id, Project: &project, Path: stagedPath}
	err = n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var events []protocol.Event
		var regErr error
		tree, events, regErr = store.RegisterCreatedWorktree(ctx, db, tree, false)
		if regErr != nil {
			return regErr
		}
		_, regErr = store.RecordEvents(ctx, db, n.ID(), events)
		return regErr
	})
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = staged.Discard(cleanup)
		return engine.IsolatedWorktree{}, err
	}
	n.publish()
	discard := func(dctx context.Context) error {
		cleanup, cancel := context.WithTimeout(dctx, 30*time.Second)
		defer cancel()
		var referenced bool
		err := n.profile.Store.Node.Write(cleanup, func(db *sql.Conn) error {
			if err := db.QueryRowContext(cleanup, "SELECT EXISTS(SELECT 1 FROM sessions WHERE worktree=?1)", tree.ID.String()).Scan(&referenced); err != nil {
				return err
			}
			if referenced {
				return nil
			}
			remEvents, remErr := store.FinishRemovedWorktree(cleanup, db, tree.ID)
			if remErr != nil {
				return remErr
			}
			_, remErr = store.RecordEvents(cleanup, db, n.ID(), remEvents)
			return remErr
		})
		if err != nil || referenced {
			return err
		}
		n.publish()
		unlock := n.locks.roots(source.Project.Path, source.Worktree.Path)
		defer unlock()
		return staged.Discard(cleanup)
	}
	return engine.IsolatedWorktree{
		ID:      tree.ID,
		Path:    tree.Path,
		Branch:  staged.Branch,
		Discard: discard,
	}, nil
}
