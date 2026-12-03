package client

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// SaveSnapshotFile atomically persists a non-authoritative cached Snapshot to
// path so a remote Client (Desktop or Mobile) can display the last known view
// immediately on restart and resume incrementally via node_resume.
func SaveSnapshotFile(path string, snapshot protocol.Snapshot) error {
	if path == "" || snapshot.Cursor == 0 {
		return nil
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".snapshot-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// LoadSnapshotFile reads a previously persisted Snapshot for expectedNode.
// Corrupt, missing, or mismatched files return (zero, false).
func LoadSnapshotFile(path string, expectedNode protocol.NodeID) (protocol.Snapshot, bool) {
	if path == "" {
		return protocol.Snapshot{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return protocol.Snapshot{}, false
	}
	var snapshot protocol.Snapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return protocol.Snapshot{}, false
	}
	if snapshot.Node != expectedNode || snapshot.Cursor == 0 {
		return protocol.Snapshot{}, false
	}
	return snapshot, true
}
