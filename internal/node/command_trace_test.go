package node

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStartSessionFailureTraceAndReplay(t *testing.T) {
	t.Setenv("SAILRY_TELEMETRY", "off")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(root, "profile")
	closeLog, err := logging.Install(profile, "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	node, err := startFixtureNode(t.Context(), profile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = node.Stop(context.Background()) })
	session := sessionFixture(t, node)
	// A real storage constraint fails after admission, inside session creation.
	if err := node.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		_, err := db.ExecContext(t.Context(), "CREATE UNIQUE INDEX private_fixture_index ON sessions(owner)")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	draft := protocol.DefaultConversationStart()
	draft.Config, draft.Execution, draft.UseExplicitConfig = &session.Config, protocol.ConversationExecutionModel, true
	draft.Message.Text = "private_fixture_message"
	request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "start_session", Data: &draft})
	second := protocol.NewRequest(node.ID(), request.Command)
	var levels []slog.Level
	var reports []logging.Fields
	var stack []uintptr
	logging.SetReportWithTrace(func(level slog.Level, fields logging.Fields, pcs []uintptr) {
		if fields["request"] != request.ID.String() && fields["request"] != second.ID.String() {
			return
		}
		levels = append(levels, level)
		reports = append(reports, logging.Remote(fields))
		if level == slog.LevelError {
			stack = pcs
		}
	})
	defer logging.SetReport(nil)
	logPath, err := logging.CurrentFile()
	if err != nil {
		t.Fatal(err)
	}
	var originalRef string
	for i := range 2 {
		a, err := node.Dispatch(t.Context(), node.ID(), request)
		if err != nil {
			t.Fatal(err)
		}
		result := <-a.Completion
		if result.Fault == nil || result.Fault.Code != protocol.ErrorCodeInternal || !result.Fault.ReportOwned ||
			result.Fault.ReportIncident != (i == 0) || strings.Contains(result.Fault.Message, "private_fixture") {
			t.Fatalf("fault %d = %+v", i, result.Fault)
		}
		if i == 0 {
			originalRef = result.Fault.ReportRef
		} else if _, err := logging.IncidentTail(logPath, result.Fault.ReportRef, time.Time{}); !errors.Is(err, logging.ErrUnavailable) {
			t.Fatalf("receipt replay created a selectable incident: %v", err)
		}
	}
	if _, err := logging.IncidentTail(logPath, originalRef, time.Time{}); err != nil {
		t.Fatalf("original incident is unavailable after replay: %v", err)
	}
	if len(reports) != 2 || levels[0] != slog.LevelError || levels[1] != slog.LevelWarn ||
		reports[0]["stage"] != "session_create" || reports[0]["cause_code"] != "storage_constraint" ||
		reports[0]["command_stage"] != "completion" || reports[1]["stage"] != "receipt_lookup" ||
		strings.Contains(fmt.Sprint(reports), "private_fixture") {
		t.Fatalf("levels %v, reports %v", levels, reports)
	}
	checkOrigin := func(suffix string) {
		t.Helper()
		frames := runtime.CallersFrames(stack)
		for {
			frame, more := frames.Next()
			if strings.HasSuffix(frame.Function, suffix) {
				return
			}
			if !more {
				t.Fatalf("missing origin frame %q", suffix)
			}
		}
	}
	checkOrigin(".startSessionDraft")

	// Reject a new request before session creation, in the ledger insert.
	if err := node.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		if _, err := db.ExecContext(t.Context(), "CREATE UNIQUE INDEX private_fixture_admit ON requests(status) WHERE status='admitted'"); err != nil {
			return err
		}
		_, err := db.ExecContext(t.Context(), "INSERT INTO requests(caller,id,body,status) VALUES(x'00','fixture',x'00','admitted')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err = node.Dispatch(t.Context(), node.ID(), second)
	fault, ok := errors.AsType[*protocol.Fault](err)
	if !ok || fault.Code != protocol.ErrorCodeInternal || !fault.ReportOwned || !fault.ReportIncident ||
		len(reports) != 3 || levels[2] != slog.LevelError || reports[2]["stage"] != "receipt_admit" ||
		reports[2]["cause_code"] != "storage_constraint" || reports[2]["command_stage"] != "admission" ||
		strings.Contains(fmt.Sprint(reports[2]), "private_fixture") {
		t.Fatalf("admission fault %v, reports %v", err, reports)
	}
	checkOrigin("admission.Admit")
}

func TestCommandTraceKeepsUncertainOutcomesAndDropsRetryMarkers(t *testing.T) {
	var trace commandTrace
	trace.capture("transaction", &store.TaskWorktreeRequired{})
	trace.capture("transaction", store.ErrSessionRemovalActive)
	trace.replay(&protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown})
	if trace.stage != "" || trace.stack.Key != "" || trace.replayed {
		t.Fatal("an internal retry or unknown outcome looked like a completed failure")
	}
}
