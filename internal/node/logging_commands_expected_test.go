package node

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRejectCommandExpectedClassifications(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	var level slog.Level
	var fields logging.Fields
	logging.SetReport(func(severity slog.Level, values logging.Fields) { level, fields = severity, values })
	t.Cleanup(func() { logging.SetReport(nil) })

	for _, test := range []struct {
		name      string
		kind      string
		fault     *protocol.Fault
		want      slog.Level
		wantStage string
	}{
		{
			name:  "read turn revision conflict",
			kind:  "read_turn",
			fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "history revision changed"},
			want:  slog.LevelWarn,
		},
		{
			name:  "read conversation run revision conflict",
			kind:  "read_conversation_run",
			fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "history revision changed"},
			want:  slog.LevelWarn,
		},
		{
			name:  "provider usage unavailable",
			kind:  "read_provider_account_usage",
			fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "upstream 429"},
			want:  slog.LevelWarn,
		},
		{
			name:  "provider usage outcome unknown",
			kind:  "read_provider_account_usage",
			fault: &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "timeout"},
			want:  slog.LevelWarn,
		},
		{
			name:  "provider usage internal stays error",
			kind:  "read_provider_account_usage",
			fault: &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "bug"},
			want:  slog.LevelError,
		},
		{
			name:  "update project conflict",
			kind:  "update_project",
			fault: &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "directory is already registered"},
			want:  slog.LevelWarn,
		},
		{
			name:  "create project conflict",
			kind:  "create_project",
			fault: &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "directory is already registered"},
			want:  slog.LevelWarn,
		},
		{
			name:      "WSL preflight failure",
			kind:      "install_wsl_host",
			fault:     &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "WSL preflight failed: private distribution output"},
			want:      slog.LevelError,
			wantStage: "wsl_preflight",
		},
		{
			name:      "open ssh terminal dial failed",
			kind:      "open_ssh_terminal",
			fault:     &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connection refused", SSHReason: protocol.SSHDialFailed},
			want:      slog.LevelWarn,
			wantStage: "dial",
		},
		{
			name:      "open ssh terminal auth failed",
			kind:      "open_ssh_terminal",
			fault:     &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "auth failed", SSHReason: protocol.SSHAuthFailed},
			want:      slog.LevelWarn,
			wantStage: "authenticate",
		},
		{
			name:  "open ssh terminal unclassified unavailable stays error",
			kind:  "open_ssh_terminal",
			fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "unexpected"},
			want:  slog.LevelError,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields = nil
			span := logging.NewQuery("command", slog.String("operation", test.kind))
			delivered := rejectCommand(span, test.kind, test.fault, false)
			if !delivered.ReportOwned || delivered.ReportIncident != (test.want == slog.LevelError) || fields["report_ref"] != delivered.ReportRef {
				t.Fatalf("unexpected delivery %+v for %v", delivered, fields)
			}
			if level != test.want || fields["phase"] != logging.Failed || fields["code"] != string(test.fault.Code) {
				t.Fatalf("logged %v %v, want %v with failed/%s", level, fields, test.want, test.fault.Code)
			}
			if test.wantStage != "" && logging.Remote(fields)["stage"] != test.wantStage {
				t.Fatalf("diagnostic stage missing: %v", fields)
			}
			if test.fault.SSHReason != "" && fields["reason"] != string(test.fault.SSHReason) {
				t.Fatalf("ssh diagnostic reason missing: %v", fields)
			}
		})
	}
}
