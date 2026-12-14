package archcheck_test

import (
	"os/exec"
	"strings"
	"testing"
)

// A product can compile its native module declarations and the Bot hooks
// without importing the executing Node or selecting any project modules.
func TestNativeModuleContractsExcludeRuntime(t *testing.T) {
	const base = "github.com/sailry/sailry-harness/"
	for _, entry := range []string{"./sdk/native/bot", "./sdk/native/node/api", "./internal/node/moduleapi", "./modules/bot/node"} {
		t.Run(entry, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "go", "list", "-p", "3", "-mod=readonly", "-deps", entry)
			cmd.Dir = repoRoot(t)
			deps, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list: %v\n%s", err, deps)
			}
			for dep := range strings.Lines(string(deps)) {
				path := strings.TrimSpace(dep)
				switch strings.TrimPrefix(path, base) {
				case "internal/node", "internal/node/store", "internal/node/agent/engine", "internal/node/agent/model", "internal/turso", "internal/assembly/host", "sdk/native/node/runtime":
					t.Errorf("native declaration imports runtime %s", path)
				}
				botEntry := entry == "./sdk/native/bot" || entry == "./modules/bot/node"
				botModule := path == base+"modules/bot/service" || path == base+"modules/bot/node"
				if strings.HasPrefix(path, base+"modules/") && !(botEntry && botModule) {
					t.Errorf("native declaration selects another module: %s", path)
				}
			}
		})
	}
}
