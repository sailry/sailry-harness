package engine

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRecordTurnFailureSuppressesErrorLevelOnDoomLoopAbort(t *testing.T) {
	closeLogs, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	var levels []slog.Level
	logging.SetReport(func(level slog.Level, fields logging.Fields) {
		if fields["area"] == "agent" && fields["operation"] == "turn" {
			levels = append(levels, level)
		}
	})
	defer logging.SetReport(nil)

	fault := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "turn stopped after 5 consecutive identical failing tool calls"}
	run := protocol.ConversationRun{
		Status: protocol.ConversationStatusFailed,
		Error:  fault,
	}
	recordTurnFailure(run, &doomLoopAbortError{fault: fault})
	closeLogs()
	if len(levels) != 1 || levels[0] != slog.LevelWarn {
		t.Fatalf("doom loop emitted levels %v, want [WARN]", levels)
	}
}
