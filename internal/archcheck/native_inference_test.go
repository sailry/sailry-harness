package archcheck_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// Check the real entry points, independent of build tags used to run this test.
func TestDefaultNativeInferenceBoundary(t *testing.T) {
	const base = "github.com/sailry/sailry-harness/internal/"
	for _, entry := range []string{"./cmd/sailry-desktop", "./cmd/sailry-host"} {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-p", "3", "-mod=readonly", "-tags=", "-deps", entry)
		cmd.Dir = repoRoot(t)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", entry, err, out)
		}
		deps := strings.Fields(string(out))
		for _, path := range []string{"localmodels/decision", "localmodels/embedding", "localmodels/onnx", "localmodels/ocr", "speech"} {
			if slices.Contains(deps, base+path) {
				t.Errorf("%s links the optional runtime %s", entry, path)
			}
		}
		if slices.Contains(deps, base+"speech/capture") != strings.HasSuffix(entry, "desktop") {
			t.Errorf("unexpected microphone dependencies in %s", entry)
		}
	}
}
