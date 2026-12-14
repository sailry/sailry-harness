package archcheck_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/buildprofile"
)

const modulePrefix = "github.com/sailry/sailry-harness/modules/"

// Check transitive dependencies too. An SDK helper can silently pull in a
// second feature even when the two modules have no direct import edge.
func TestIndependentModulePackages(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-f",
		`{{.ImportPath}} {{join .Deps " "}}`, "./modules/...")
	cmd.Dir = repoRoot(t)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list modules: %v\n%s", err, output)
	}
	for line := range strings.Lines(string(output)) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		owner, _, _ := strings.Cut(strings.TrimPrefix(fields[0], modulePrefix), "/")
		for _, dep := range fields[1:] {
			if other, ok := strings.CutPrefix(dep, modulePrefix); ok {
				if id, _, _ := strings.Cut(other, "/"); id == owner {
					continue
				}
				t.Errorf("%s selects another module: %s", fields[0], dep)
			}
		}
	}
}

func TestMinimalPresetOmitsAllModules(t *testing.T) {
	plan, err := buildprofile.Resolve("all", false)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-deps",
		"-tags="+strings.Join(plan.Tags, ","), "./cmd/sailry-desktop", "./cmd/sailry-host")
	cmd.Dir = repoRoot(t)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list minimal preset: %v\n%s", err, output)
	}
	for dep := range strings.Lines(string(output)) {
		if strings.HasPrefix(dep, modulePrefix) {
			t.Errorf("minimal preset includes %s", strings.TrimSpace(dep))
		}
	}
}
