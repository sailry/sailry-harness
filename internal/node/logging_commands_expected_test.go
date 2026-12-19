package node

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRejectHostCommandDiagnostics(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	var level slog.Level
	var fields logging.Fields
	logging.SetReport(func(severity slog.Level, values logging.Fields) { level, fields = severity, values })
	t.Cleanup(func() { logging.SetReport(nil) })

	check := func(kind string, fault *protocol.Fault, stage, reason string) {
		t.Helper()
		fields = nil
		message := fault.Message
		span := logging.NewQuery("command", slog.String("operation", kind))
		delivered := rejectCommand(span, kind, fault, false)
		if !delivered.ReportIncident || delivered.Message != message || delivered.Code != fault.Code || level != slog.LevelError {
			t.Fatalf("unexpected %s delivery: %+v, level %v", kind, delivered, level)
		}
		for _, got := range []logging.Fields{fields, logging.Remote(fields)} {
			if got["stage"] != stage || (reason == "" && got["reason"] != nil) || (reason != "" && got["reason"] != reason) || strings.Contains(fmt.Sprint(got), "private-fixture") {
				t.Fatalf("%s: want %q/%q without private output, got %v", kind, stage, reason, got)
			}
		}
	}
	const first = "WSL preflight failed: "
	const failed = "WSL command failed (1): "
	for _, tc := range []struct{ message, reason string }{
		{"WSL launch failed: private-fixture", "wsl_launch_failed"},
		{failed + "WSL Host requires x64 or arm64", "wsl_platform_unsupported"},
		{failed + "WSL Host requires GNU libc 2.34 or later", "wsl_glibc_requirement"},
		{failed + "Enable systemd in this WSL2 distribution before installing Host", "wsl_systemd_disabled"},
		{failed + "The systemd manager is still starting", "wsl_systemd_starting"},
		{failed + "The systemd manager is not running", "wsl_systemd_not_running"},
		{failed + "private-fixture\nA working systemd user manager is required", "wsl_user_manager_unavailable"},
		{failed + "Required command is unavailable: curl", "wsl_tool_unavailable"},
		{failed + "A Host service already exists; pair the existing Host instead", "wsl_service_exists"},
		{failed + "Host files or data already exist; pair the existing Host instead", "wsl_files_exist"},
		{failed + "Required command is unavailable: private-fixture", ""},
		{failed + "The systemd manager is still starting private-fixture", ""},
		{"WSL command failed (2): The systemd manager is still starting", ""},
	} {
		check("install_wsl_host", &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: first + tc.message}, "wsl_preflight", tc.reason)
	}
	check("install_wsl_host", &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: failed + "The systemd manager is still starting"}, "wsl_install", "")
	check("update_ssh_host", &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, SSHReason: protocol.SSHUpdateUnconfirmed}, "confirm_update", "ssh_update_unconfirmed")
	for _, kind := range []string{"update_ssh_host", "browse_ssh_directory", "download_ssh_file", "finish_ssh_upload", "modify_ssh_file"} {
		check(kind, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "private-fixture", SSHReason: protocol.SSHDialFailed}, "dial", "ssh_dial_failed")
	}
}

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
		name       string
		kind       string
		fault      *protocol.Fault
		want       slog.Level
		wantStage  string
		wantUpdate string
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
			name:       "update ssh host verification",
			kind:       "update_ssh_host",
			fault:      &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "Host update failed during checksum verification", SSHReason: protocol.SSHCommandNonzeroExit},
			want:       slog.LevelError,
			wantStage:  "read_result",
			wantUpdate: "verification",
		},
		{
			name:      "update ssh host nonzero exit",
			kind:      "update_ssh_host",
			fault:     &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "installer stderr: private-update-output", SSHReason: protocol.SSHCommandNonzeroExit},
			want:      slog.LevelError,
			wantStage: "read_result",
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
			remote := logging.Remote(fields)
			if stage, _ := remote["host_update_stage"].(string); stage != test.wantUpdate {
				t.Fatalf("update stage = %q, want %q", stage, test.wantUpdate)
			}
			fields["host_update_stage"] = "private-update-output"
			if strings.Contains(fmt.Sprint(remote, logging.Remote(fields)), "private-update-output") {
				t.Fatal("remote diagnostic leaked installer output")
			}
			if test.wantStage != "" && remote["stage"] != test.wantStage {
				t.Fatalf("diagnostic stage missing: %v", fields)
			}
			if reason := string(test.fault.SSHReason); reason != "" && (fields["reason"] != reason || remote["reason"] != reason) {
				t.Fatalf("ssh diagnostic reason missing: %v", fields)
			}
		})
	}
}
