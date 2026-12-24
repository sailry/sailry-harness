package store

import (
	"database/sql"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"weak"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Measure incremental appends after loading a long session. The database writes
// and history extension run together, as they do in a turn.
func BenchmarkExtendLongAgentState(b *testing.B) {
	storage, _, session, turn, now := agentHistoryFixture(b, protocol.WorkModeCode)
	ctx := b.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		state := AgentState{Session: session, Records: make([]canonical.Record, 4096)}
		var err error
		state.history, err = historyRevision(ctx, db, session.ID)
		if err != nil {
			return err
		}
		b.ReportAllocs()
		for b.Loop() {
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "step"))
			record := canonical.NewRecord(turn, "message", &msg, now)
			record.Provenance.Author = "assistant"
			if _, _, err = AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
			old := len(state.Records)
			var shared int
			state, shared, err = ExtendAgentState(ctx, db, session.ID, state)
			if err != nil {
				return err
			}
			if shared != old || len(state.Records) != old+1 {
				return fmt.Errorf("expected one new record after %d, got %d", old, len(state.Records))
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
}

func TestColdHistoryKeepsOnePrivateAppend(t *testing.T) {
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		appendText := func() error {
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "step"))
			record := canonical.NewRecord(turn, "message", &msg, now)
			record.Provenance.Author = "assistant"
			_, _, err := AppendCanonical(ctx, db, session.ID, record)
			return err
		}
		for range 128 {
			if err := appendText(); err != nil {
				return err
			}
		}
		start, err := ExtendAgentReplayState(ctx, db, session.ID, AgentState{})
		if err != nil {
			return err
		}
		if err = appendText(); err != nil {
			return err
		}
		next, err := ExtendAgentReplayState(ctx, db, session.ID, start)
		if err != nil {
			return err
		}
		if len(start.Records) != 128 || cap(start.Records) != 128 || len(next.Records) != 129 || cap(next.Records) != 129 || &start.Records[0] != &next.Records[0] {
			return fmt.Errorf("cold or extended snapshot lost its read-only prefix")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentStateIndependentExtensions(t *testing.T) {
	var base AgentState
	records := make([]canonical.Record, 8, 16)
	records[0].ID = "first"
	base.appendRecords(records)
	if cap(base.Records) != len(base.Records) {
		t.Fatal("published history has writable capacity")
	}
	const branches = 12
	var results [branches]AgentState
	var join sync.WaitGroup
	for i := range results {
		join.Go(func() {
			s := base
			s.appendRecords([]canonical.Record{{ID: fmt.Sprint(i)}})
			results[i] = s
		})
	}
	join.Wait()
	copyOfBase := append(base.Records, canonical.Record{ID: "ephemeral"})
	shared := 0
	for i, result := range results {
		if len(result.Records) != 9 || result.Records[8].ID != fmt.Sprint(i) || result.Records[0].ID != "first" || len(result.Records) != cap(result.Records) {
			t.Fatalf("branch %d corrupted", i)
		}
		if &result.Records[0] == &base.Records[0] {
			shared++
		}
	}
	if shared != 1 || len(base.Records) != 8 || copyOfBase[8].ID != "ephemeral" {
		t.Fatalf("used spare capacity %d times", shared)
	}
}

func TestExtendAgentStateHistoryBytes(t *testing.T) {
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var state AgentState
		for i := range 3 {
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, fmt.Sprint("step ", i)))
			record := canonical.NewRecord(turn, "message", &msg, now)
			record.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
			next, reused, err := ExtendAgentState(ctx, db, session.ID, state)
			if err != nil {
				return err
			}
			if reused != len(state.Records) || next.HistoryBytes <= state.HistoryBytes {
				return fmt.Errorf("incorrect extension after step %d", i)
			}
			state = next
		}
		cold, err := LoadAgentState(ctx, db, session.ID)
		if err != nil {
			return err
		}
		var expected uint64
		if err := db.QueryRowContext(ctx, "SELECT SUM(length(body)) FROM agent_events WHERE session=?1", session.ID.String()).Scan(&expected); err != nil {
			return err
		}
		if cold.HistoryBytes != expected || state.HistoryBytes != expected {
			return fmt.Errorf("cold and incremental history bytes %d and %d, want %d", cold.HistoryBytes, state.HistoryBytes, expected)
		}
		state.history++
		reset, reused, err := ExtendAgentState(ctx, db, session.ID, state)
		if err == nil && (reset.HistoryBytes != expected || reused != 0) {
			return fmt.Errorf("retained history cost from different revision")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Exercise a cold load with escaped, multi-line tool-like text.
func BenchmarkLoadAgentStateHistory(b *testing.B) {
	b.Run("repeated", func(b *testing.B) { benchmarkHistoryText(b, false) })
	b.Run("distinct", func(b *testing.B) { benchmarkHistoryText(b, true) })
}

func benchmarkHistoryText(b *testing.B, distinct bool) {
	storage, _, session, turn, now := agentHistoryFixture(b, protocol.WorkModeCode)
	ctx := b.Context()
	const count = 128
	text := strings.Repeat("a log line with \"quotes\" and a path\n", 256)
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for i := range count {
			body := text
			if distinct {
				body = fmt.Sprint(i, text)
			}
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, body))
			record := canonical.NewRecord(turn, "message", &msg, now)
			record.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		for b.Loop() {
			state, err := LoadAgentState(ctx, db, session.ID)
			if err != nil {
				return err
			}
			if len(state.Records) != count {
				return fmt.Errorf("loaded %d records", len(state.Records))
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
}

// Reload a fixed history instead of appending to it. A rising post-close heap
// then signals retained data rather than legitimate conversation growth.
func TestAgentHistoryMemoryStress(t *testing.T) {
	if os.Getenv("SAILRY_MEMORY_STRESS") == "" {
		t.Skip("run the memory stress suite")
	}
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	const count = 2048
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		display := protocol.DefaultToolDisplay()
		display.Label = "Read file"
		for i := range 24 {
			display.Locales[fmt.Sprint("locale-", i)] = fmt.Sprint("Read file ", i)
		}
		text := strings.Repeat("read \"document\" from workspace\n", 512)
		for i := range count {
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, fmt.Sprint(i, text)))
			record := canonical.NewRecord(turn, "message", &msg, now)
			record.Provenance.Author = "assistant"
			record.Metadata.Presentation = &canonical.Presentation{Displays: map[string]protocol.ToolDisplay{"read": display}}
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var baseline uint64
	for round := range 16 {
		var ref weak.Pointer[canonical.Record]
		var open, closed runtime.MemStats
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			state, err := LoadAgentState(ctx, db, session.ID)
			if err != nil {
				return err
			}
			if len(state.Records) != count || state.Records[count-1].Metadata.Presentation.Displays["read"].Locales["locale-23"] != "Read file 23" {
				return fmt.Errorf("incomplete history in round %d", round+1)
			}
			ref = weak.Make(&state.Records[0])
			runtime.GC()
			runtime.ReadMemStats(&open)
			runtime.KeepAlive(state)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		runtime.ReadMemStats(&closed)
		if round == 0 {
			baseline = closed.HeapAlloc
		}
		t.Logf("round=%d open=%d KiB closed=%d KiB growth=%d KiB", round+1, open.HeapAlloc>>10, closed.HeapAlloc>>10, (int64(closed.HeapAlloc)-int64(baseline))/1024)
		if ref.Value() != nil || closed.HeapAlloc > baseline+4<<20 {
			t.Fatalf("history retained after round %d", round+1)
		}
	}
}

func TestReplayLeavesToolPresentationInHistory(t *testing.T) {
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var warm AgentState
		for i := range 2 {
			name := fmt.Sprintf("fixture_%d", i)
			request := canonical.ToolRequest{ID: fmt.Sprintf("call_%d", i), Name: name, Arguments: []byte("{}")}
			call := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &request}), now)
			call.Provenance.Author = "assistant"
			display := protocol.DefaultToolDisplay()
			display.Label = "Fixture"
			call.Metadata.Presentation = &canonical.Presentation{
				Speaker:   "Alex",
				Displays:  map[string]protocol.ToolDisplay{name: display},
				Groupings: map[string]protocol.ToolGrouping{name: protocol.ToolGroupingSequence},
				Tools:     map[string]protocol.ToolPresentation{name: protocol.ToolPresentationSummary},
			}
			if _, _, err := AppendCanonical(ctx, db, session.ID, call); err != nil {
				return err
			}
			var err error
			warm, err = ExtendAgentReplayState(ctx, db, session.ID, warm)
			if err != nil {
				return err
			}
		}
		cold, err := ExtendAgentReplayState(ctx, db, session.ID, AgentState{})
		if err != nil {
			return err
		}
		full, shared, err := ExtendAgentState(ctx, db, session.ID, warm)
		if err != nil {
			return err
		}
		if shared != 0 || len(full.Records) != 2 || len(warm.Records) != 2 || len(cold.Records) != 2 || warm.HistoryBytes != full.HistoryBytes {
			return fmt.Errorf("incomplete history or reused reduced records")
		}
		for i, rec := range full.Records {
			name := fmt.Sprintf("fixture_%d", i)
			p := rec.Metadata.Presentation
			if p == nil || p.Displays[name].Label != "Fixture" || p.Groupings[name] != protocol.ToolGroupingSequence || p.Tools[name] != protocol.ToolPresentationSummary {
				return fmt.Errorf("missing presentation in full history at %d", i)
			}
			for _, state := range []AgentState{warm, cold} {
				replay := state.Records[i]
				p := replay.Metadata.Presentation
				if p == nil || p.Speaker != "Alex" || p.Displays != nil || p.Tools != nil || p.Groupings != nil || replay.Message().Content[0].Data.(*canonical.ToolRequest).Name != name {
					return fmt.Errorf("unexpected speaker, display or request in replay at %d", i)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
