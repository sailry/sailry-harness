package telemetry

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/sailry/sailry-harness/internal/node/logging"
)

func TestSSHHostUpdateReport(t *testing.T) {
	t.Parallel()
	c, remote := control(true, false)
	defer c.Close()
	c.Record(slog.LevelError, logging.Fields{
		"area": "command", "operation": "update_ssh_host", "phase": logging.Failed, "code": "unavailable",
		"stage": "read_result", "reason": "ssh_command_nonzero_exit", "host_update_stage": "verification",
		"detail": plantedPath, "stderr": plantedSecret,
	})
	c.reports.Wait()
	_, reports := remote.sent()
	if len(reports) != 1 {
		t.Fatalf("reports = %d, want 1", len(reports))
	}
	assertClean(t, "SSH update report", reports[0])
	lines := bytes.SplitN(reports[0], []byte("\n"), 4)
	var event sentry.Event
	if len(lines) < 3 || json.Unmarshal(lines[2], &event) != nil {
		t.Fatal("invalid Sentry envelope")
	}
	if event.Tags["sailry.host_update_stage"] != "verification" || event.Tags["sailry.stage"] != "read_result" || event.Tags["sailry.reason"] != "ssh_command_nonzero_exit" {
		t.Fatalf("unexpected SSH update tags: %v", event.Tags)
	}
}
