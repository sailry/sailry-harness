package logging

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWrapStackAndAttr(t *testing.T) {
	if WrapStack(nil) != nil {
		t.Fatal("WrapStack(nil) returned non-nil")
	}
	if StackPCs(nil) != nil || StackAttr(nil).Key != "" {
		t.Fatal("nil error produced stack PCs or attr")
	}

	base := errors.New("boom")
	wrapped := WrapStack(base)
	if !errors.Is(wrapped, base) || wrapped.Error() != "boom" {
		t.Fatalf("wrapped error lost cause: %v", wrapped)
	}
	pcs := StackPCs(wrapped)
	if len(pcs) == 0 {
		t.Fatal("WrapStack captured no PCs")
	}
	// Wrapping a second time is idempotent and keeps the original PCs.
	again := WrapStack(fmt.Errorf("outer: %w", wrapped))
	if againPCs := StackPCs(again); len(againPCs) != len(pcs) || againPCs[0] != pcs[0] {
		t.Fatalf("double WrapStack replaced origin PCs: got %v, want %v", againPCs, pcs)
	}
	frame, _ := runtime.CallersFrames(pcs).Next()
	if !strings.Contains(frame.Function, "TestWrapStackAndAttr") {
		t.Fatalf("origin frame = %q, want TestWrapStackAndAttr", frame.Function)
	}
	if attr := StackAttr(wrapped); attr.Key != stackPCsAttrKey {
		t.Fatalf("StackAttr key = %q, want %q", attr.Key, stackPCsAttrKey)
	}
}

func TestStackPCsStayOutOfLogsAndReachTraceCallback(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	closeLog, err := Install(profile, "desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()

	var gotFields Fields
	var gotPCs []uintptr
	SetReportWithTrace(func(_ slog.Level, fields Fields, pcs []uintptr) {
		gotFields, gotPCs = fields, pcs
	})
	defer SetReportWithTrace(nil)

	originErr := WrapStack(errors.New("local failure"))
	Emit(slog.LevelError, slog.String("area", "desktop"), slog.String("operation", "chat_action_failed"),
		slog.String("phase", Failed), slog.String("code", "internal"), StackAttr(originErr))

	if len(gotPCs) == 0 {
		t.Fatal("SetReportWithTrace did not receive origin PCs")
	}
	if _, leaked := gotFields[stackPCsAttrKey]; leaked {
		t.Fatalf("_stack_pcs leaked into Fields: %v", gotFields)
	}
	if remote := Remote(gotFields); remote[stackPCsAttrKey] != nil {
		t.Fatalf("_stack_pcs leaked into Remote: %v", remote)
	}
	path, err := CurrentFile()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), stackPCsAttrKey) {
		t.Fatalf("_stack_pcs leaked into log file: %s", raw)
	}
	tail, err := Tail(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(tail), stackPCsAttrKey) {
		t.Fatalf("_stack_pcs leaked into Tail: %s", tail)
	}

	// Legacy SetReport remains backwards-compatible.
	var legacyCalled bool
	SetReport(func(_ slog.Level, fields Fields) {
		legacyCalled = fields["operation"] == "chat_action_failed"
	})
	Emit(slog.LevelError, slog.String("area", "desktop"), slog.String("operation", "chat_action_failed"),
		slog.String("phase", Failed), slog.String("code", "internal"), StackAttr(originErr))
	if !legacyCalled {
		t.Fatal("SetReport callback was not invoked")
	}
}

func TestRemoteNewDiagnosticAllowlists(t *testing.T) {
	// Desktop origin_operation allowed when valid token and phase == Failed.
	desktop := Remote(Fields{
		"area": "desktop", "operation": "chat_action_failed", "phase": Failed,
		"code": "internal", "origin_operation": "rename_session",
	})
	if desktop["origin_operation"] != "rename_session" {
		t.Fatalf("desktop origin_operation = %v, want rename_session", desktop["origin_operation"])
	}
	// Reject invalid desktop origin_operation.
	for _, bad := range []string{"/Users/me/file", "RenameSession", "a..b", "has space", strings.Repeat("a", 65)} {
		if got := Remote(Fields{"area": "desktop", "operation": "chat_action_failed", "phase": Failed, "code": "internal", "origin_operation": bad}); got["origin_operation"] != nil {
			t.Errorf("invalid origin_operation %q escaped: %v", bad, got)
		}
	}
	// origin_operation is not emitted for non-desktop areas or non-failed phases.
	if got := Remote(Fields{"area": "command", "operation": "submit_turn", "phase": Failed, "code": "internal", "origin_operation": "rename_session"}); got["origin_operation"] != nil {
		t.Errorf("command area leaked origin_operation: %v", got)
	}

	// Agent stage, tool, and tool_doom_loop reason_code.
	agent := Remote(Fields{
		"area": "agent", "operation": "turn", "phase": Failed, "code": "invalid_request",
		"stage": "tools", "tool": "official.sailry-code.dispatch_project_task", "reason_code": "tool_doom_loop",
	})
	if agent["stage"] != "tools" || agent["tool"] != "official.sailry-code.dispatch_project_task" || agent["reason_code"] != "tool_doom_loop" {
		t.Fatalf("agent remote fields = %v", agent)
	}
	for _, goodTool := range []string{"mcp", "third_party", "builtin.run_command", "builtin.process.run", "official.browser.open_page"} {
		if got := Remote(Fields{"area": "agent", "operation": "tool_execution", "phase": Failed, "code": "internal", "tool": goodTool}); got["tool"] != goodTool {
			t.Errorf("valid tool %q rejected: %v", goodTool, got)
		}
	}
	for _, badTool := range []string{"private_local_tool", "builtin.Bad", "official.bad--pack.tool", "official.pack-.tool", "official.pack.a.b", "/Users/x/tool", strings.Repeat("a", 65)} {
		if got := Remote(Fields{"area": "agent", "operation": "tool_execution", "phase": Failed, "code": "internal", "tool": badTool}); got["tool"] != nil {
			t.Errorf("invalid tool %q escaped: %v", badTool, got)
		}
	}
	for _, badStage := range []string{"unknown_stage", "/Users/x", "Tools"} {
		if got := Remote(Fields{"area": "agent", "operation": "turn", "phase": Failed, "code": "internal", "stage": badStage}); got["stage"] != nil {
			t.Errorf("invalid agent stage %q escaped: %v", badStage, got)
		}
	}
}
