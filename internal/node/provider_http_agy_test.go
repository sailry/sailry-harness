package node

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRunAgyUsageCLIUsesCapturedNodeEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture is unix-only")
	}
	binDir := t.TempDir()
	script := filepath.Join(binDir, "agy")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '{\"ok\":true}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Process PATH intentionally lacks binDir, simulating a GUI macOS .app bundle.
	t.Setenv("PATH", "/usr/bin:/bin")
	env := process.NewEnvironment([]string{"PATH=" + binDir + ":/usr/bin:/bin"})
	n := &Node{environment: env}
	resp, err := n.runAgyUsageCLI(t.Context())
	if err != nil {
		t.Fatalf("runAgyUsageCLI failed with captured PATH: %v", err)
	}
	if resp.Status != 200 || resp.Body != `{"ok":true}` {
		t.Fatalf("unexpected response: %+v", resp)
	}

	missing := &Node{environment: process.NewEnvironment([]string{"PATH=" + t.TempDir()})}
	_, err = missing.runAgyUsageCLI(t.Context())
	var fault *protocol.Fault
	if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotConfigured {
		t.Fatalf("missing agy binary error = %v, want not_configured fault", err)
	}
}
