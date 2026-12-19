package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

// Run alone: runtime counters cover the whole Go process. Cold means no prior
// AgentState, not an empty filesystem or database page cache.
func TestPerfAgentHistory(t *testing.T) {
	switch os.Getenv("SAILRY_PERF") {
	case "":
		t.Skip("set SAILRY_PERF=quick, full or soak")
	case "quick", "full", "soak":
	default:
		t.Fatal("unknown SAILRY_PERF mode")
	}
	positive := func(name string) int {
		t.Helper()
		n, err := strconv.Atoi(os.Getenv(name))
		if err != nil || n < 1 {
			t.Fatalf("%s must be a positive integer", name)
		}
		return n
	}
	count := positive("SAILRY_PERF_RECORDS")
	payload := positive("SAILRY_PERF_PAYLOAD_BYTES")
	repeats := positive("SAILRY_PERF_REPEATS")
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	ids := make([]string, count)
	var stored uint64
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for i := range count {
			record := perfHistoryRecord(turn, now, i, count, payload)
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return fmt.Errorf("append record %d: %w", i, err)
			}
			ids[i] = record.ID
		}
		return db.QueryRowContext(ctx, "SELECT SUM(length(body)) FROM agent_events WHERE session=?1", session.ID.String()).Scan(&stored)
	}); err != nil {
		t.Fatal(err)
	}

	logMetric := func(metric string, value float64) { t.Logf("PERF %s %.6f", metric, value) }
	rollback := errors.New("roll back the sample append")
	for round := range repeats {
		var state AgentState
		var before, after, live, closed runtime.MemStats
		var load, snapshot, extend time.Duration
		var entries int
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			runtime.GC()
			runtime.ReadMemStats(&before)
			start := time.Now()
			var err error
			state, err = LoadAgentState(ctx, db, session.ID)
			load = time.Since(start)
			runtime.ReadMemStats(&after)
			if err != nil {
				return err
			}
			if len(state.Records) != count || state.HistoryBytes != stored || state.Session.ID != session.ID {
				return fmt.Errorf("cold history: got %d records and %d bytes, want %d and %d", len(state.Records), state.HistoryBytes, count, stored)
			}
			for i, record := range state.Records {
				if record.ID != ids[i] || record.Turn != turn {
					return fmt.Errorf("unexpected record at %d", i)
				}
			}
			runtime.GC()
			runtime.ReadMemStats(&live)
			start = time.Now()
			view, err := ReadConversationSnapshot(ctx, db, session.ID, 20, nil)
			snapshot = time.Since(start)
			if err != nil {
				return err
			}
			page := view.Page
			entries = len(page.Entries)
			if page.Session != session.ID || len(page.Runs) != 1 || page.Runs[0].Turn != turn || entries == 0 || page.Entries[entries-1].ID != ids[count-1] {
				return fmt.Errorf("unexpected snapshot: %d runs, %d entries", len(page.Runs), entries)
			}
			return nil
		}); err != nil {
			t.Fatalf("sample %d: %v", round+1, err)
		}

		// Real append, but keep the same committed history for every sample.
		ref := weak.Make(&state.Records[0])
		err := storage.Node.Write(ctx, func(db *sql.Conn) error {
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Follow-up step"))
			record := canonical.NewRecord(turn, "message", &msg, now)
			record.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
			start := time.Now()
			next, shared, err := ExtendAgentState(ctx, db, session.ID, state)
			extend = time.Since(start)
			if err != nil {
				return err
			}
			if shared != count || len(next.Records) != count+1 || next.Records[count].ID != record.ID || next.HistoryBytes <= stored {
				return fmt.Errorf("invalid extension: %d reused, %d total", shared, len(next.Records))
			}
			cold, err := LoadAgentState(ctx, db, session.ID)
			if err != nil {
				return err
			}
			if cold.HistoryBytes != next.HistoryBytes || !reflect.DeepEqual(cold.Records, next.Records) || !reflect.DeepEqual(cold.Context, next.Context) {
				return errors.New("incremental history differs from fresh load")
			}
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatalf("sample %d: expected rollback, got %v", round+1, err)
		}
		state = AgentState{}
		runtime.GC()
		runtime.ReadMemStats(&closed)
		if ref.Value() != nil {
			t.Fatalf("sample %d retained the record array", round+1)
		}
		logMetric("history_load_ms", float64(load)/float64(time.Millisecond))
		logMetric("history_alloc_bytes", float64(after.TotalAlloc-before.TotalAlloc))
		logMetric("history_extend_ms", float64(extend)/float64(time.Millisecond))
		logMetric("history_snapshot_ms", float64(snapshot)/float64(time.Millisecond))
		logMetric("history_snapshot_entries_count", float64(entries))
		logMetric("history_live_heap_bytes", float64(live.HeapAlloc))
		logMetric("history_closed_heap_bytes", float64(closed.HeapAlloc))
	}
}

// One request/result pair per 32 records. Only the result's text field is
// payload bytes; its JSON envelope and the other messages remain small.
func perfHistoryRecord(turn protocol.TurnID, now time.Time, i, count, payload int) canonical.Record {
	call := fmt.Sprintf("lookup-%d", i/32)
	const tool = "fixture_output"
	author := "assistant"
	var message canonical.Message
	switch {
	case i%32 == 0 && i+1 < count:
		request := canonical.ToolRequest{ID: call, Name: tool, Arguments: json.RawMessage(`{"path":"build.log"}`)}
		message = canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &request})
	case i%32 == 1:
		const line = "build log: read \"file\" from workspace\n"
		text := strings.Repeat(line, payload/len(line)+1)[:payload]
		body, err := json.Marshal(map[string]string{"call": call, "text": text})
		if err != nil {
			panic(err)
		}
		result := canonical.ToolResponse{ID: call, Name: tool, Format: canonical.JSON, Status: canonical.ToolSuccess,
			Revision: fmt.Sprintf("%x", blake3.Sum256(body)), Result: canonical.Payload{Value: body}}
		message = canonical.NewMessage(canonical.User, canonical.Block{Kind: "tool_response", Data: &result})
		author = "tool"
	default:
		message = canonical.NewMessage(canonical.Assistant, canonical.Text(0, fmt.Sprintf("Checked workspace step %d.\n", i)))
	}
	record := canonical.NewRecord(turn, "message", &message, now)
	record.Provenance.Author = author
	return record
}
