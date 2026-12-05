package node

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestGitInspectionDeadlineLogging(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	var level slog.Level
	var fields logging.Fields
	logging.SetReport(func(severity slog.Level, values logging.Fields) { level, fields = severity, values })
	t.Cleanup(func() { logging.SetReport(nil) })

	const deadline = protocol.GitInspectionDeadlineExceeded
	for _, test := range []struct {
		name, kind string
		code       protocol.ErrorCode
		reason     protocol.GitInspectionReason
		details    *protocol.FaultDetails
		want       slog.Level
	}{
		{"deadline", "inspect_git", protocol.ErrorCodeBusy, deadline, nil, slog.LevelWarn},
		{"head changed", "inspect_git", protocol.ErrorCodeConflict, protocol.GitInspectionHeadChanged, nil, slog.LevelWarn},
		{"index changed", "inspect_git", protocol.ErrorCodeConflict, protocol.GitInspectionIndexChanged, nil, slog.LevelWarn},
		{"unclassified conflict", "inspect_git", protocol.ErrorCodeConflict, "", nil, slog.LevelError},
		{"unclassified busy", "inspect_git", protocol.ErrorCodeBusy, "", nil, slog.LevelError},
		{"status command busy", "inspect_git", protocol.ErrorCodeBusy, protocol.GitInspectionStatusNonzeroExit, nil, slog.LevelError},
		{"wrong code", "inspect_git", protocol.ErrorCodeUnavailable, deadline, nil, slog.LevelError},
		{"other command", "read_git_diff", protocol.ErrorCodeBusy, deadline, nil, slog.LevelError},
		{"system diagnostic", "inspect_git", protocol.ErrorCodeBusy, deadline, &protocol.FaultDetails{Kind: "system_diagnostic"}, slog.LevelError},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields = nil
			fault := &protocol.Fault{Code: test.code, GitInspectionReason: test.reason, Details: test.details}
			span := logging.NewQuery("command", slog.String("operation", test.kind))
			rejectCommand(span, test.kind, fault, false)
			if level != test.want || fields["phase"] != logging.Failed || fields["code"] != string(test.code) {
				t.Fatalf("logged %v %v, want %v with failed/%s", level, fields, test.want, test.code)
			}
			if test.reason == deadline && (fields["stage"] != "read_deadline" || fields["reason"] != string(deadline)) {
				t.Fatalf("deadline fields were lost: %v", fields)
			}
		})
	}
}
