package node

import (
	"context"
	"database/sql"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const staleCacheAge = time.Hour

// cleanStorage reclaims profile disk space without affecting active sessions:
// pre-upgrade database copies, rotated diagnostic logs, stale tmp/cache files,
// orphaned removed-session database rows, WAL/database compaction, and unused
// clean managed project worktrees.
func (node *Node) cleanStorage(ctx context.Context) (protocol.StorageCleanupResult, error) {
	node.storageCleanMu.Lock()
	defer node.storageCleanMu.Unlock()

	working := node.power.Hold()
	defer working()

	profile := node.profile.Ownership.Path
	storageDir := filepath.Join(profile, "storage")

	removedBackups, backupBytes := store.PruneUpgradeBackups(profile)
	removedLogs, logBytes := pruneRotatedLogs(profile)
	removedCache, cacheBytes := pruneStaleCache(profile, time.Now())

	dbBefore := dirRegularBytes(storageDir)

	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		return store.PruneRemovedSessions(ctx, db)
	}); err != nil {
		if ctx.Err() != nil {
			return protocol.StorageCleanupResult{}, ctx.Err()
		}
		slog.Warn("storage cleanup failed to prune removed sessions", "error", err)
	}

	compactedNode, err := node.profile.Store.Node.Compact(ctx)
	if err != nil && ctx.Err() != nil {
		return protocol.StorageCleanupResult{}, ctx.Err()
	}
	if err != nil {
		slog.Warn("storage cleanup failed to compact node store", "error", err)
	}

	compactedKnowledge := false
	if node.profile.Store.Knowledge != nil {
		var kErr error
		compactedKnowledge, kErr = node.profile.Store.Knowledge.Compact(ctx)
		if kErr != nil && ctx.Err() != nil {
			return protocol.StorageCleanupResult{}, ctx.Err()
		}
		if kErr != nil {
			slog.Warn("storage cleanup failed to compact knowledge store", "error", kErr)
		}
	}

	dbAfter := dirRegularBytes(storageDir)
	var dbSaved uint64
	if dbBefore > dbAfter {
		dbSaved = dbBefore - dbAfter
	}

	removedWorktrees := node.sweepUnusedManagedWorktrees(ctx)

	return protocol.StorageCleanupResult{
		ReclaimedBytes:        backupBytes + dbSaved + logBytes + cacheBytes,
		RemovedUpgradeBackups: removedBackups,
		RemovedLogs:           removedLogs,
		RemovedCacheFiles:     removedCache,
		RemovedWorktrees:      removedWorktrees,
		Compacted:             compactedNode || compactedKnowledge,
	}, nil
}

func pruneRotatedLogs(profile string) (removed uint32, reclaimed uint64) {
	for _, app := range []string{"desktop", "host"} {
		dir := filepath.Join(profile, "logs", app)
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		f, err := root.Open(".")
		if err != nil {
			_ = root.Close()
			continue
		}
		entries, err := f.ReadDir(-1)
		_ = f.Close()
		if err != nil {
			_ = root.Close()
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasPrefix(name, "current-") || (!strings.HasSuffix(name, ".log") && !strings.HasSuffix(name, ".log.gz")) {
				continue
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			if err := root.Remove(name); err == nil {
				removed++
				if info.Size() > 0 {
					reclaimed += uint64(info.Size())
				}
			}
		}
		_ = root.Close()
	}
	return removed, reclaimed
}

func pruneStaleCache(profile string, now time.Time) (removed uint32, reclaimed uint64) {
	for _, sub := range []string{"tmp", "cache"} {
		dir := filepath.Join(profile, sub)
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		f, err := root.Open(".")
		if err != nil {
			_ = root.Close()
			continue
		}
		entries, err := f.ReadDir(-1)
		_ = f.Close()
		if err != nil {
			_ = root.Close()
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasSuffix(name, ".lock") {
				continue
			}
			info, err := entry.Info()
			if err != nil || now.Sub(info.ModTime()) < staleCacheAge {
				continue
			}
			var size uint64
			if entry.IsDir() {
				size = rootSubtreeBytes(root, name)
				if err := root.RemoveAll(name); err == nil {
					removed++
					reclaimed += size
				}
			} else if info.Mode().IsRegular() {
				if info.Size() > 0 {
					size = uint64(info.Size())
				}
				if err := root.Remove(name); err == nil {
					removed++
					reclaimed += size
				}
			}
		}
		_ = root.Close()
	}
	return removed, reclaimed
}

func dirRegularBytes(path string) uint64 {
	var total uint64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			total += uint64(info.Size())
		}
		return nil
	})
	return total
}

func rootSubtreeBytes(root *os.Root, name string) uint64 {
	var total uint64
	_ = fs.WalkDir(root.FS(), name, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			total += uint64(info.Size())
		}
		return nil
	})
	return total
}
