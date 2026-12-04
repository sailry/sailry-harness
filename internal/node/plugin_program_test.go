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

func TestExecuteDeclaredProgramUsesCapturedEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture is unix-only")
	}
	binDir := t.TempDir()
	script := filepath.Join(binDir, "sample-cli")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '{\"arg\":\"%s\",\"env\":\"%s\"}' \"$1\" \"$SAMPLE_FLAG\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	n := &Node{environment: process.NewEnvironment([]string{"PATH=" + binDir + ":/usr/bin:/bin"})}
	declared := protocol.PluginProgramDeclaration{
		ID:      "usage",
		Command: "sample-cli",
		Args:    []string{"--usage"},
		Env:     map[string]string{"SAMPLE_FLAG": "ok"},
	}
	resp, err := n.executeDeclaredProgram(t.Context(), declared)
	if err != nil {
		t.Fatalf("executeDeclaredProgram failed: %v", err)
	}
	if resp.Status != 200 || resp.Body != `{"arg":"--usage","env":"ok"}` {
		t.Fatalf("unexpected response: %+v", resp)
	}

	missing := &Node{environment: process.NewEnvironment([]string{"PATH=" + t.TempDir()})}
	_, err = missing.executeDeclaredProgram(t.Context(), declared)
	var fault *protocol.Fault
	if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotConfigured {
		t.Fatalf("missing command error = %v, want not_configured fault", err)
	}
}
