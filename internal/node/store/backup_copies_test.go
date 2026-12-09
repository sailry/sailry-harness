package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestEarlierUpgradeCopiesAreDropped(t *testing.T) {
	t.Parallel()
	backups := t.TempDir()
	for _, name := range []string{beforeUpgradePrefix + "old", beforeUpgradePrefix + "older", beforeUpgradePrefix + "new", "archive", ".upgrade-scratch"} {
		if err := os.MkdirAll(filepath.Join(backups, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(backups, name, "node.turso"), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A file that only shares the prefix is not a copy.
	if err := os.WriteFile(filepath.Join(backups, beforeUpgradePrefix+"note"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dropEarlierUpgradeCopies(backups, beforeUpgradePrefix+"new")
	entries, err := os.ReadDir(backups)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	want := []string{".upgrade-scratch", "archive", beforeUpgradePrefix + "new", beforeUpgradePrefix + "note"}
	if !slices.Equal(names, want) {
		t.Fatalf("entries = %q, want %q", names, want)
	}
	if body, err := os.ReadFile(filepath.Join(backups, beforeUpgradePrefix+"new", "node.turso")); err != nil || string(body) != beforeUpgradePrefix+"new" {
		t.Fatalf("kept copy = %q, %v", body, err)
	}
}

func TestExpiredUpgradeCopiesArePruned(t *testing.T) {
	t.Parallel()
	profile := t.TempDir()
	backups := filepath.Join(profile, "storage", "backups")
	expired := filepath.Join(backups, beforeUpgradePrefix+"expired")
	fresh := filepath.Join(backups, beforeUpgradePrefix+"fresh")
	other := filepath.Join(backups, "other")
	for _, dir := range []string{expired, fresh, other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "node.turso"), []byte("payload-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	oldTime := now.Add(-beforeUpgradeRetention - time.Hour)
	if err := os.Chtimes(expired, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	pruneExpiredUpgradeCopies(backups, now)
	if _, err := os.Stat(expired); !os.IsNotExist(err) {
		t.Fatalf("expired copy was not removed: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh copy was removed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("unrelated directory was removed: %v", err)
	}

	removed, reclaimed := PruneUpgradeBackups(profile)
	if removed != 1 || reclaimed != uint64(len("payload-bytes")) {
		t.Fatalf("PruneUpgradeBackups = (%d, %d), want (1, %d)", removed, reclaimed, len("payload-bytes"))
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatalf("fresh copy was not removed by manual prune: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("unrelated directory was removed by manual prune: %v", err)
	}
}
