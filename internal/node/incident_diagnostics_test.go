package node

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/telemetry"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestIncidentDiagnosticsSelection(t *testing.T) {
	server := newSentryFixture(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	closeLog, err := logging.Install(filepath.Join(root, "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	node := systemNodeFixture(t, Options{Telemetry: telemetry.Options{Lookup: environment(map[string]string{"SAILRY_SENTRY_DSN": server.dsn()})}})
	// Isolate manual diagnostics from automatic deliveries in this fixture.
	logging.SetReport(nil)
	selected, other := uuid.NewString(), uuid.NewString()
	for _, ref := range []string{selected, other} {
		logging.Emit(slog.LevelError, slog.String("area", "command"), slog.String("phase", "failed"),
			slog.String("operation", "start_session"), slog.String("report_ref", ref), slog.String("detail", "private-detail"))
	}
	for range 501 {
		logging.Emit(slog.LevelInfo, slog.String("area", "runtime"), slog.String("operation", "noise"))
	}
	send := func(ref string) *protocol.Fault {
		t.Helper()
		cmd := protocol.Command{Kind: "send_diagnostics"}
		if ref != "" {
			cmd.Data = protocol.IncidentDiagnostics{ReportRef: ref}
		}
		wire, err := json.Marshal(cmd)
		if err != nil {
			t.Fatal(err)
		}
		var decoded protocol.Command
		if err = json.Unmarshal(wire, &decoded); err != nil || decoded.Kind != "send_diagnostics" || decoded.Durable() {
			t.Fatalf("unexpected wire command: %s, %v", wire, err)
		}
		return dispatchFixture(t, node, node.ID(), protocol.NewRequest(node.ID(), decoded)).Fault
	}
	if fault := send(selected); fault != nil {
		t.Fatalf("selected diagnostics failed: %v", fault)
	}
	if server.count() != 1 {
		t.Fatal("missing selected report")
	}
	body := server.bodies[0]
	if bytes.Count(body, []byte(selected)) != 1 || bytes.Contains(body, []byte(other)) || bytes.Contains(body, []byte("private-detail")) || !bytes.Contains(body, []byte("start_session")) || bytes.Count(body, []byte("noise")) > 20 {
		t.Fatal("selected incident lost its context, leaked other records or sent a full tail")
	}
	for _, ref := range []string{"invalid", uuid.NewString()} {
		if send(ref) == nil {
			t.Error("missing selection fell back to a generic report")
		}
	}
	if server.count() != 1 {
		t.Fatal("invalid selections triggered delivery")
	}
	if fault := send(""); fault != nil || server.count() != 2 || bytes.Contains(server.bodies[1], []byte("report_ref")) {
		t.Fatal("generic report linked an incident")
	}
	node.telemetry.Configure(protocol.TelemetrySettings{InstallationID: uuid.New(), Errors: true})
	if send(selected) == nil || server.count() != 2 {
		t.Fatal("selected report crossed identity reset")
	}
}
