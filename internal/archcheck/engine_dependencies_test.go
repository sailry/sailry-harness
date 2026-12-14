package archcheck_test

import (
	"os/exec"
	"strings"
	"testing"
)

// Source-level import rules cannot catch a transport pulled through a shared
// service. Inspect the production graph, excluding the engine's test fixtures.
func TestEngineExcludesRemoteTransport(t *testing.T) {
	for _, entry := range []string{"./internal/node/agent/engine", "./sdk/runtime/native", "./sdk/runtime/loop", "./sdk/runtime/acp"} {
		t.Run(entry, func(t *testing.T) { checkNoRemoteTransport(t, entry) })
	}
}

func checkNoRemoteTransport(t *testing.T, engine string) {
	const link = "github.com/sailry/sailry-harness/internal/link"
	cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-deps", engine)
	cmd.Dir = repoRoot(t)
	deps, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps %s: %v\n%s", engine, err, deps)
	}
	for dep := range strings.Lines(string(deps)) {
		path := strings.TrimSpace(dep)
		// internal/link/contract and peertransport contain only contracts.
		if path == link || strings.HasPrefix(path, "github.com/libp2p/") {
			t.Fatalf("%s imports remote transport %s; inspect with go run ./cmd/harness why %s %s", engine, path, engine, path)
		}
	}
}

func TestHeadlessHostExcludesDesktop(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-deps", "./sdk/host/headless")
	cmd.Dir = repoRoot(t)
	deps, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("headless dependencies: %v: %s", err, deps)
	}
	for dep := range strings.Lines(string(deps)) {
		path := strings.TrimSpace(dep)
		if strings.HasPrefix(path, "github.com/egoist/mygo/ui") || strings.HasPrefix(path, "github.com/sailry/sailry-harness/internal/desktop/") || path == "github.com/sailry/sailry-harness/internal/hostui" {
			t.Fatal(path)
		}
	}
}
