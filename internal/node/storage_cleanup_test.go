//go:build integration

package node

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStorageCleanupReclaimsProfileSpace(t *testing.T) {
	node := serviceTestNode(t, moduleapi.Assembly{})
	profile := node.profile.Ownership.Path

	// Seed a pre-upgrade database backup copy.
	upgradeDir := filepath.Join(profile, "storage", "backups", "node-before-upgrade-fixture")
	if err := os.MkdirAll(upgradeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upgradeDir, "node.turso"), make([]byte, 8192), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed a rotated log alongside active current.log and writer.lock.
	logDir := filepath.Join(profile, "logs", "desktop")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rotatedLog := filepath.Join(logDir, "current-2026-01-01T00-00-00.000.log.gz")
	activeLog := filepath.Join(logDir, "current.log")
	lockFile := filepath.Join(logDir, "writer.lock")
	if err := os.WriteFile(rotatedLog, make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(activeLog, []byte("active\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed stale and fresh files in tmp/.
	tmpDir := filepath.Join(profile, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	staleFile := filepath.Join(tmpDir, "stale.tmp")
	freshFile := filepath.Join(tmpDir, "fresh.tmp")
	if err := os.WriteFile(staleFile, make([]byte, 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(staleFile, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	result := acceptanceDo[protocol.StorageCleanupResult](t, node, protocol.Command{Kind: "clean_storage"})
	if !result.Compacted {
		t.Fatalf("Compacted = false, want true")
	}
	if result.RemovedUpgradeBackups != 1 {
		t.Fatalf("RemovedUpgradeBackups = %d, want 1", result.RemovedUpgradeBackups)
	}
	if result.RemovedLogs != 1 {
		t.Fatalf("RemovedLogs = %d, want 1", result.RemovedLogs)
	}
	if result.RemovedCacheFiles != 1 {
		t.Fatalf("RemovedCacheFiles = %d, want 1", result.RemovedCacheFiles)
	}
	if result.ReclaimedBytes < 8192+2048+1024 {
		t.Fatalf("ReclaimedBytes = %d, want >= %d", result.ReclaimedBytes, 8192+2048+1024)
	}

	if _, err := os.Stat(upgradeDir); !os.IsNotExist(err) {
		t.Fatalf("upgrade backup was not removed: %v", err)
	}
	if _, err := os.Stat(rotatedLog); !os.IsNotExist(err) {
		t.Fatalf("rotated log was not removed: %v", err)
	}
	if _, err := os.Stat(activeLog); err != nil {
		t.Fatalf("active log was removed: %v", err)
	}
	if _, err := os.Stat(lockFile); err != nil {
		t.Fatalf("writer.lock was removed: %v", err)
	}
	if _, err := os.Stat(staleFile); !os.IsNotExist(err) {
		t.Fatalf("stale tmp file was not removed: %v", err)
	}
	if _, err := os.Stat(freshFile); err != nil {
		t.Fatalf("fresh tmp file was removed: %v", err)
	}
}
