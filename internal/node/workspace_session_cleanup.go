package node

import (
	"context"
	"database/sql"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const worktreeCleanupCooldown = time.Minute

// Concurrent session removals and the startup sweep can select the same target.
// Only automatic cleanup consults this state; no timer schedules another removal.
type keptWorktrees struct {
	mu        sync.Mutex
	until     map[protocol.WorktreeID]time.Time
	nextPrune time.Time
}

func (kept *keptWorktrees) contains(id protocol.WorktreeID, now time.Time) bool {
	kept.mu.Lock()
	defer kept.mu.Unlock()
	return now.Before(kept.until[id])
}

func (kept *keptWorktrees) remember(id protocol.WorktreeID, now time.Time) time.Time {
	kept.mu.Lock()
	defer kept.mu.Unlock()
	until := now.Add(worktreeCleanupCooldown)
	if kept.until == nil {
		kept.until = make(map[protocol.WorktreeID]time.Time)
	}
	if !now.Before(kept.nextPrune) {
		maps.DeleteFunc(kept.until, func(_ protocol.WorktreeID, deadline time.Time) bool { return !now.Before(deadline) })
		kept.nextPrune = until
	}
	kept.until[id] = until
	return until
}

// removeSessionWorkspaces removes what removed sessions alone used. The
// private workspace of a session without a project goes with the session. A
// managed Git worktree goes when Git removes it as it would for the user:
// clean, on a branch, unlocked and with no operation under way. Any other
// managed worktree is kept for the worktree manager, where it shows as unused.
// Archiving removes nothing.
func (node *Node) removeSessionWorkspaces(sessions []protocol.SessionID) {
	if node.begin() != nil {
		return
	}
	defer node.work.Done()
	var leftovers []store.SessionLeftover
	err := node.profile.Store.Node.Read(node.ctx, func(db *sql.Conn) error {
		var err error
		leftovers, err = store.ReadSessionLeftovers(node.ctx, db, sessions)
		return err
	})
	if err != nil {
		if node.ctx.Err() == nil {
			slog.Error("session workspace cleanup failed", "error", err)
		}
		return
	}
	profile := node.profile.Ownership.Path
	attempted := make(map[protocol.WorktreeID]bool)
	for _, leftover := range leftovers {
		switch tree := leftover.Worktree; {
		case tree.Project == nil && tree.Path == core.SessionWorkspace(profile, leftover.Session):
			node.removePrivateWorkspace(leftover.Session, tree.Path)
		case tree.Project != nil && !attempted[tree.ID]:
			attempted[tree.ID] = true
			node.removeUnusedWorktree(tree)
		}
	}
}

func (node *Node) removePrivateWorkspace(session protocol.SessionID, path string) {
	node.transfers.Remove(path)
	node.watches.remove(path)
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err == nil {
		err = parent.RemoveAll(session.String())
		_ = parent.Close()
	}
	// A directory still in use stays for the sweep at the next start.
	if err != nil && !os.IsNotExist(err) {
		slog.Warn("session workspace kept", "session", session.String(), "error", err)
	}
}

func (node *Node) removeUnusedWorktree(tree protocol.Worktree) bool {
	remove := node.workspace.RemoveUnusedWorktree
	if remove == nil {
		return false
	}
	ctx := node.ctx
	// Keep the checkout and its registration ordered against workspace effects.
	release := node.locks.change(tree.Path)
	defer release()
	if node.keptWorktrees.contains(tree.ID, time.Now()) {
		return false
	}
	capture, err := node.captureWorktreeRemoval(ctx, tree.ID)
	if err != nil || capture.Worktree.Path != tree.Path {
		return false
	}
	path := capture.Worktree.Path
	var reserved bool
	err = node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		reserved, err = store.ReserveWorktreeCleanup(ctx, db, tree)
		return err
	})
	if err != nil || !reserved {
		return false
	}
	// Keep only the checkout lock during Git inspection and removal. No
	// storage lease or transcript publication lock spans this callback.
	started := time.Now()
	removed, removalErr := func() (removed bool, err error) {
		// This extension previously ran behind the writer's panic boundary.
		defer func() {
			if recover() != nil {
				err = &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "worktree cleanup failed unexpectedly"}
			}
		}()
		return remove(ctx, capture, func() { node.transfers.Remove(path) })
	}()
	if elapsed := time.Since(started); elapsed >= time.Second {
		logging.Emit(slog.LevelInfo, slog.String("area", "workspace"), slog.String("operation", "slow_worktree_cleanup"), slog.Int64("duration_us", elapsed.Microseconds()))
	}
	settle := context.WithoutCancel(ctx)
	var unlock func()
	if removed && removalErr == nil {
		unlock = node.agent.LockPublication()
	}
	err = node.profile.Store.Node.Write(settle, func(db *sql.Conn) error {
		if removed && removalErr == nil {
			changes, err := store.FinishRemovedWorktree(settle, db, tree.ID)
			if err != nil {
				return err
			}
			if _, err := store.RecordEvents(settle, db, node.ID(), changes); err != nil {
				return err
			}
		}
		return store.ReleaseWorktreeCleanup(settle, db, tree.ID)
	})
	if unlock != nil {
		unlock()
	}
	if err != nil {
		slog.Error("worktree cleanup settlement failed", "worktree", tree.ID.String(), "error", err)
		return false
	}
	if removalErr != nil {
		until := node.keptWorktrees.remember(tree.ID, time.Now())
		slog.Info("managed worktree kept", "worktree", tree.ID.String(), "path", path, "reason", removalErr, "auto_cleanup_not_before", until)
		return false
	}
	if !removed {
		return false
	}
	node.watches.remove(path)
	node.publish()
	return true
}

// sweepUnusedManagedWorktrees removes clean managed project worktrees that no
// active or archived session references.
func (node *Node) sweepUnusedManagedWorktrees(ctx context.Context) uint32 {
	if node.workspace.RemoveUnusedWorktree == nil {
		return 0
	}
	var unused []protocol.Worktree
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		unused, err = store.ReadUnusedManagedWorktrees(ctx, db)
		return err
	})
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("managed worktree sweep failed", "error", err)
		}
		return 0
	}
	var removed uint32
	for _, tree := range unused {
		if ctx.Err() != nil {
			break
		}
		if node.removeUnusedWorktree(tree) {
			removed++
		}
	}
	return removed
}

// sweepSessionWorkspaces removes the private workspaces of removed sessions
// and unused managed project worktrees that an earlier process left behind.
func (node *Node) sweepSessionWorkspaces() {
	if entries, err := os.ReadDir(filepath.Dir(core.SessionWorkspace(node.profile.Ownership.Path, protocol.SessionID{}))); err == nil {
		sessions := []protocol.SessionID{}
		for _, entry := range entries {
			if session, err := protocol.ParseSessionID(entry.Name()); err == nil && entry.IsDir() {
				sessions = append(sessions, session)
			}
		}
		if len(sessions) > 0 {
			go node.removeSessionWorkspaces(sessions)
		}
	}
	if node.workspace.RemoveUnusedWorktree != nil && node.begin() == nil {
		go func() {
			defer node.work.Done()
			node.sweepUnusedManagedWorktrees(node.ctx)
		}()
	}
}
