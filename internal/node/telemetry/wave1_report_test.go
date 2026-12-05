package telemetry

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/sailry/sailry-harness/internal/node/logging"
)

func TestStackPreservesSailryCodeFilenames(t *testing.T) {
	trace := &sentry.Stacktrace{
		Frames: []sentry.Frame{
			{
				Module:   "github.com/sailry/sailry-harness/internal/node",
				Function: "Run",
				AbsPath:  "/Users/dev/sailry-go/internal/node/node.go",
				Lineno:   42,
			},
			{
				Module:   "github.com/sailry/sailry-code/modules/code/tasks/node",
				Function: "Handle",
				AbsPath:  "/Users/dev/sailry-code/modules/code/tasks/node/service.go",
				Lineno:   99,
			},
			{
				Module:   "net/http",
				Function: "Serve",
				AbsPath:  "/usr/local/go/src/net/http/server.go",
				Lineno:   10,
			},
		},
	}
	got := stack(trace)
	if got == nil || len(got.Frames) != 3 {
		t.Fatalf("frames = %+v", got)
	}
	if got.Frames[0].Filename != "internal/node/node.go" || !got.Frames[0].InApp {
		t.Errorf("harness frame = %+v, want internal/node/node.go + InApp", got.Frames[0])
	}
	if got.Frames[1].Filename != "modules/code/tasks/node/service.go" || !got.Frames[1].InApp {
		t.Errorf("code frame = %+v, want modules/code/tasks/node/service.go + InApp", got.Frames[1])
	}
	if got.Frames[2].Filename != "" || got.Frames[2].InApp {
		t.Errorf("stdlib frame = %+v, want empty Filename + !InApp", got.Frames[2])
	}
}

func TestStackTrimpathFilenamesAndWrapperStripping(t *testing.T) {
	trace := &sentry.Stacktrace{
		Frames: []sentry.Frame{
			{
				Module:   "github.com/sailry/sailry-harness/internal/desktop/live",
				Function: "(*Runtime).rename",
				Filename: "github.com/sailry/sailry-harness/internal/desktop/live/runtime.go",
				Lineno:   1262,
			},
			{
				Module:   "github.com/sailry/sailry-harness/internal/desktop/live",
				Function: "(*Runtime).report",
				Filename: "github.com/sailry/sailry-harness/internal/desktop/live/runtime.go",
				Lineno:   1240,
			},
			{
				Module:   "github.com/sailry/sailry-harness/internal/desktop/kit",
				Function: "RecordFailure",
				Filename: "github.com/sailry/sailry-harness/internal/desktop/kit/failure.go",
				Lineno:   31,
			},
			{
				Module:   "github.com/sailry/sailry-harness/internal/node/logging",
				Function: "Emit",
				Filename: "github.com/sailry/sailry-harness/internal/node/logging/logging.go",
				Lineno:   209,
			},
			{
				Module:   "log/slog",
				Function: "LogAttrs",
				Filename: "log/slog/logger.go",
				Lineno:   266,
			},
			{
				Module:   "github.com/sailry/sailry-harness/internal/node/telemetry",
				Function: "(*Control).Record",
				Filename: "github.com/sailry/sailry-harness/internal/node/telemetry/report.go",
				Lineno:   282,
			},
		},
	}
	got := stack(trace)
	if got == nil || len(got.Frames) != 1 {
		t.Fatalf("frames after stripping = %+v, want 1 caller frame", got)
	}
	top := got.Frames[0]
	if top.Function != "(*Runtime).rename" || top.Filename != "internal/desktop/live/runtime.go" || !top.InApp {
		t.Fatalf("top frame = %+v", top)
	}

	// A single synthetic plumbing frame is never wiped to empty.
	single := stack(&sentry.Stacktrace{Frames: []sentry.Frame{{
		Module:   "github.com/sailry/sailry-harness/internal/node/telemetry",
		Function: "(*Control).Record",
		Lineno:   1,
	}}})
	if single == nil || len(single.Frames) != 1 {
		t.Fatalf("single-frame stack emptied: %+v", single)
	}
}

func captureOriginErrorForTest() error {
	return logging.WrapStack(errors.New("origin failure"))
}

func TestRecordWithTraceOriginAndDiagnosticTags(t *testing.T) {
	c, remote := control(true, false)
	defer c.Close()

	originErr := captureOriginErrorForTest()
	c.RecordWithTrace(slog.LevelError, logging.Fields{
		"area": "desktop", "operation": "chat_action_failed", "origin_operation": "rename_session",
		"phase": logging.Failed, "code": "internal", "detail": plantedPath,
	}, logging.StackPCs(originErr))
	c.RecordWithTrace(slog.LevelError, logging.Fields{
		"area": "desktop", "operation": "chat_action_failed", "origin_operation": "archive_session",
		"phase": logging.Failed, "code": "internal",
	}, logging.StackPCs(originErr))
	c.RecordWithTrace(slog.LevelError, logging.Fields{
		"area": "agent", "operation": "turn", "phase": logging.Failed, "code": "invalid_request",
		"stage": "tools", "tool": "official.sailry-code.dispatch_project_task",
	}, logging.StackPCs(originErr))
	c.reports.Wait()

	_, reports := remote.sent()
	if len(reports) != 3 {
		t.Fatalf("reports = %d, want 3", len(reports))
	}
	byMessage := map[string]sentry.Event{}
	for i, raw := range reports {
		assertClean(t, "diagnostic report", raw)
		lines := bytes.SplitN(raw, []byte("\n"), 4)
		var event sentry.Event
		if len(lines) < 3 || json.Unmarshal(lines[2], &event) != nil {
			t.Fatalf("report %d invalid envelope", i)
		}
		byMessage[event.Message] = event
	}
	rename, ok := byMessage["desktop.chat_action_failed:internal:rename_session"]
	if !ok {
		t.Fatalf("missing rename_session event in %v", byMessage)
	}
	archive, ok := byMessage["desktop.chat_action_failed:internal:archive_session"]
	if !ok {
		t.Fatalf("missing archive_session event in %v", byMessage)
	}
	turn, ok := byMessage["agent.turn:invalid_request:official.sailry-code.dispatch_project_task"]
	if !ok {
		t.Fatalf("missing agent.turn event in %v", byMessage)
	}
	if rename.Tags["sailry.origin_operation"] != "rename_session" {
		t.Errorf("rename tags = %v", rename.Tags)
	}
	if rename.Fingerprint[0] == archive.Fingerprint[0] {
		t.Errorf("distinct origin_operations grouped together: %v", rename.Fingerprint)
	}
	if turn.Tags["sailry.tool"] != "official.sailry-code.dispatch_project_task" || turn.Tags["sailry.stage"] != "tools" {
		t.Errorf("turn tags = %v", turn.Tags)
	}
	frames := rename.Exception[0].Stacktrace.Frames
	if len(frames) == 0 {
		t.Fatal("rename event has no stack frames")
	}
	top := frames[len(frames)-1]
	if !strings.Contains(top.Function, "captureOriginErrorForTest") || !top.InApp {
		t.Errorf("rename top frame = %+v, want captureOriginErrorForTest with InApp", top)
	}
}
