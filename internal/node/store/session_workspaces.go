package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// SessionLeftover is the worktree a removed session leaves without a user.
type SessionLeftover struct {
	Session  protocol.SessionID
	Worktree protocol.Worktree
}

// ReadSessionLeftovers reports, for each of sessions that is removed, the
// worktrees it used, now or in an earlier revision, that no remaining session
// uses or used. A main worktree and one whose removal is already recorded are
// never a leftover.
func ReadSessionLeftovers(ctx context.Context, db *sql.Conn, sessions []protocol.SessionID) ([]SessionLeftover, error) {
	values := []SessionLeftover{}
	for _, session := range sessions {
		rows, err := db.QueryContext(ctx, `SELECT w.id,w.project,w.path FROM worktrees w
 WHERE w.main=0 AND w.id NOT IN (SELECT worktree FROM removed_worktrees)
 AND EXISTS(SELECT 1 FROM sessions WHERE id=?1 AND state='removed')
 AND (w.id=(SELECT worktree FROM sessions WHERE id=?1) OR w.id IN (SELECT worktree FROM session_revisions WHERE session=?1))
 AND NOT EXISTS(SELECT 1 FROM sessions o WHERE o.state!='removed' AND (o.worktree=w.id
 OR EXISTS(SELECT 1 FROM session_revisions r WHERE r.session=o.id AND r.worktree=w.id)))`, session.String())
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			value := SessionLeftover{Session: session}
			var id string
			var project sql.NullString
			if err := rows.Scan(&id, &project, &value.Worktree.Path); err != nil {
				rows.Close()
				return nil, err
			}
			if value.Worktree.ID, err = protocol.ParseWorktreeID(id); err != nil {
				rows.Close()
				return nil, err
			}
			if project.Valid {
				owner, err := protocol.ParseProjectID(project.String)
				if err != nil {
					rows.Close()
					return nil, err
				}
				value.Worktree.Project = &owner
			}
			values = append(values, value)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return values, nil
}

const unusedManagedWorktree = `w.main=0 AND w.project IS NOT NULL
AND w.id NOT IN (SELECT worktree FROM removed_worktrees)
AND NOT EXISTS(SELECT 1 FROM sessions o WHERE o.state!='removed' AND (o.worktree=w.id
OR EXISTS(SELECT 1 FROM session_revisions r WHERE r.session=o.id AND r.worktree=w.id)))`

// The path lock serializes filesystem changes but not session bindings. Use
// the existing node state ledger to fence just this checkout across the two
// short transactions on either side of an external Git operation.
const cleanupPrefix = "sailry.worktree_cleanup."

func ReserveWorktreeCleanup(ctx context.Context, db *sql.Conn, tree protocol.Worktree) (bool, error) {
	unused, err := ManagedWorktreeUnused(ctx, db, tree)
	if err != nil || !unused {
		return false, err
	}
	if _, err := PrepareWorkspaceWorktreeRemoval(ctx, db, tree.ID); err != nil {
		return false, err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO agent_state(owner,key,body) VALUES('node',?1,?2)`, cleanupPrefix+tree.ID.String(), []byte("true"))
	return err == nil, err
}

func checkWorktreeCleanup(ctx context.Context, db *sql.Conn, id protocol.WorktreeID) error {
	var reserved bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_state WHERE owner='node' AND key=?1)`, cleanupPrefix+id.String()).Scan(&reserved); err != nil {
		return err
	}
	if reserved {
		return fault(protocol.ErrorCodeBusy, "worktree cleanup is in progress")
	}
	return nil
}

func ReleaseWorktreeCleanup(ctx context.Context, db *sql.Conn, id protocol.WorktreeID) error {
	_, err := db.ExecContext(ctx, `DELETE FROM agent_state WHERE owner='node' AND key=?1`, cleanupPrefix+id.String())
	return err
}

// ManagedWorktreeUnused rechecks a cleanup candidate under the writer. A
// session can bind the checkout while the sweep is waiting for its path lock.
func ManagedWorktreeUnused(ctx context.Context, db *sql.Conn, tree protocol.Worktree) (bool, error) {
	var unused bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM worktrees w WHERE w.id=?1 AND w.path=?2 AND `+unusedManagedWorktree+")", tree.ID.String(), tree.Path).Scan(&unused)
	return unused, err
}

// ReadUnusedManagedWorktrees returns non-main project worktrees whose removal
// has not been recorded and that no non-removed session (or any of its
// revisions) references.
func ReadUnusedManagedWorktrees(ctx context.Context, db *sql.Conn) ([]protocol.Worktree, error) {
	rows, err := db.QueryContext(ctx, `SELECT w.id,w.project,w.path FROM worktrees w WHERE `+unusedManagedWorktree)
	if err != nil {
		return nil, err
	}
	var values []protocol.Worktree
	for rows.Next() {
		var tree protocol.Worktree
		var id string
		var project sql.NullString
		if err := rows.Scan(&id, &project, &tree.Path); err != nil {
			rows.Close()
			return nil, err
		}
		if tree.ID, err = protocol.ParseWorktreeID(id); err != nil {
			rows.Close()
			return nil, err
		}
		if project.Valid {
			owner, err := protocol.ParseProjectID(project.String)
			if err != nil {
				rows.Close()
				return nil, err
			}
			tree.Project = &owner
		}
		values = append(values, tree)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return values, nil
}
