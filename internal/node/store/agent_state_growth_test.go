package store

import (
	"database/sql"
	"fmt"
	"sync"
	"testing"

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
