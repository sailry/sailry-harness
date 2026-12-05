package engine

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRecordTurnFailureSuppressesErrorLevelOnDoomLoopAbort(t *testing.T) {
	closeLogs, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	var levels []slog.Level
	var gotFields logging.Fields
	logging.SetReport(func(level slog.Level, fields logging.Fields) {
		if fields["area"] == "agent" && fields["operation"] == "turn" {
			levels = append(levels, level)
			gotFields = fields
		}
	})
	defer logging.SetReport(nil)

	fault := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "turn stopped after 5 consecutive identical failing tool calls"}
	run := protocol.ConversationRun{
		Status: protocol.ConversationStatusFailed,
		Error:  fault,
	}
	recordTurnFailure(run, &doomLoopAbortError{fault: fault, tool: "builtin.run_command"})
	closeLogs()
	if len(levels) != 1 || levels[0] != slog.LevelWarn {
		t.Fatalf("doom loop emitted levels %v, want [WARN]", levels)
	}
	remote := logging.Remote(gotFields)
	if remote["reason_code"] != "tool_doom_loop" || remote["stage"] != "tools" || remote["tool"] != "builtin.run_command" {
		t.Fatalf("doom loop remote fields = %v", remote)
	}
}

func TestRecordTurnFailureEmitsStageToolReportRefAndOriginStack(t *testing.T) {
	closeLogs, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLogs()

	var gotLevel slog.Level
	var gotFields logging.Fields
	var gotPCs []uintptr
	logging.SetReportWithTrace(func(level slog.Level, fields logging.Fields, pcs []uintptr) {
		if fields["area"] == "agent" && fields["operation"] == "turn" {
			gotLevel, gotFields, gotPCs = level, fields, pcs
		}
	})
	defer logging.SetReportWithTrace(nil)

	fault := &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "private task #11 already has an execution session"}
	run := protocol.ConversationRun{
		Session: protocol.NewSessionID(),
		Turn:    protocol.NewTurnID(),
		Status:  protocol.ConversationStatusFailed,
		Error:   fault,
	}
	cause := wrapTurnStage("tools", "official.sailry-code.dispatch_project_task", fault)
	recordTurnFailure(run, cause)

	if gotLevel != slog.LevelError {
		t.Fatalf("level = %v, want ERROR", gotLevel)
	}
	if len(gotPCs) == 0 {
		t.Fatal("expected origin stack PCs on turn failure")
	}
	ref, _ := gotFields["report_ref"].(string)
	if !logging.ValidReportRef(ref) {
		t.Fatalf("invalid report_ref %q in %v", ref, gotFields)
	}
	if gotFields["detail"] != fault.Message || gotFields["session"] != run.Session.String() || gotFields["turn"] != run.Turn.String() {
		t.Fatalf("local fields missing correlation/detail: %v", gotFields)
	}
	remote := logging.Remote(gotFields)
	if remote["stage"] != "tools" || remote["tool"] != "official.sailry-code.dispatch_project_task" || remote["report_ref"] != ref {
		t.Fatalf("remote fields = %v", remote)
	}
	if remote["detail"] != nil || remote["session"] != nil || remote["turn"] != nil {
		t.Fatalf("local-only fields leaked into Remote: %v", remote)
	}

	// Third-party and unknown private tools are scrubbed or omitted.
	thirdParty := objectTool("secret_custom_tool", true, true, nil)
	thirdParty.Binding = &store.ApprovalBinding{Owner: protocol.PluginReference{Name: "acme.plugin"}}
	if tok := diagnosticToolToken(&thirdParty); tok != "third_party" {
		t.Fatalf("third-party tool token = %q, want third_party", tok)
	}
	privateLocal := objectTool("private_local_tool", true, true, nil)
	if tok := diagnosticToolToken(&privateLocal); tok != "" {
		t.Fatalf("unknown private tool token = %q, want empty", tok)
	}
}
