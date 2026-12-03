package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSnapshotSkillsMapsFilesystemErrorsToTypedFaults(t *testing.T) {
	t.Parallel()
	manager := NewManager(t.TempDir())

	_, _, _, err := manager.SnapshotSkills(t.Context(), filepath.Join(t.TempDir(), "missing-skill"), "")
	var fault *protocol.Fault
	if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotFound {
		t.Fatalf("missing path fault = %v, want %s", err, protocol.ErrorCodeNotFound)
	}

	plain := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(plain, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = manager.SnapshotSkills(t.Context(), plain, "")
	if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("unsupported file fault = %v, want %s", err, protocol.ErrorCodeInvalidRequest)
	}
}
