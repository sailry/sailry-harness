package acceptance

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

// TestRunCasesFixtureSuite exercises the registered ui.* fixture scenarios
// automatically in go test so headless UI regressions are caught in CI.
func TestRunCasesFixtureSuite(t *testing.T) {
	selected := []string{
		"ui.send", "ui.stream", "ui.stop", "ui.tool-output",
		"ui.approval", "ui.question", "ui.queue", "ui.history",
		"ui.references", "ui.width", "ui.file-references", "ui.sessions",
	}
	report := RunCases(t.Context(), selected, nil, shell.Assembly{})
	if len(report.Cases) != len(selected) {
		t.Fatalf("RunCases returned %d cases, want %d", len(report.Cases), len(selected))
	}
	for _, c := range report.Cases {
		if c.Status != "passed" {
			t.Errorf("UI acceptance case %s (%s) status=%q detail=%s", c.ID, c.Title, c.Status, c.Detail)
		}
	}
}
