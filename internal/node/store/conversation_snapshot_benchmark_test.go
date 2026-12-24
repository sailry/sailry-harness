package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use the production schema and driver in a temporary profile. Keep the number
// of events per turn and the visible suffix fixed as the session grows.
func snapshotHistoryFixture(t testing.TB, count, perTurn int) (*Store, protocol.SessionID) {
	t.Helper()
	storage, _, session, first, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		run, err := visibleAgentRun(ctx, db, session.ID, first)
		if err != nil {
			return err
		}
		insert, err := db.PrepareContext(ctx, `INSERT INTO agent_events(session,id,turn,body) VALUES(?1,?2,?3,?4)`)
		if err != nil {
			return err
		}
		defer insert.Close()
		for i := range count {
			if i%perTurn == 0 {
				if i != 0 {
					run.Turn = protocol.NewTurnID()
					if err = db.QueryRowContext(ctx, `INSERT INTO turns(id,kind,plugins,session,revision,request,caller)
						SELECT ?1,kind,plugins,session,revision,request,caller FROM turns WHERE id=?2 RETURNING rowid`, run.Turn.String(), first.String()).Scan(&run.Sequence); err != nil {
						return err
					}
					if _, err = db.ExecContext(ctx, `INSERT INTO conversation_turns(session,turn) VALUES(?1,?2)`, session.ID.String(), run.Turn.String()); err != nil {
						return err
					}
				}
				run.Status = protocol.ConversationStatusCompleted
				body, err := encode(run)
				if err != nil {
					return err
				}
				if _, err = db.ExecContext(ctx, `INSERT INTO agent_runs(turn,ready,body,hooks) VALUES(?1,0,?2,X'5B5D') ON CONFLICT(turn) DO UPDATE SET body=excluded.body`, run.Turn.String(), body); err != nil {
					return err
				}
			}
			role, author := canonical.Assistant, "assistant"
			if i%perTurn == 0 {
				role, author = canonical.User, "user"
			}
			msg := canonical.NewMessage(role, canonical.Text(0, fmt.Sprintf("Workspace step %d", i)))
			record := canonical.NewRecord(run.Turn, "message", &msg, now)
			record.Provenance.Author = author
			body, err := encode(record)
			if err != nil {
				return err
			}
			if _, err = insert.ExecContext(ctx, session.ID.String(), record.ID, run.Turn.String(), body); err != nil {
				return err
			}
		}
		_, err = db.ExecContext(ctx, `INSERT INTO conversation_events(session,sequence) SELECT session,sequence FROM agent_events WHERE session=?1`, session.ID.String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage, session.ID
}

func TestSnapshotHistoryPlan(t *testing.T) {
	storage, session := snapshotHistoryFixture(t, 60, 10)
	ctx := t.Context()
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		runs, _, err := historyRuns(ctx, db, session, nil, 5)
		if err != nil {
			return err
		}
		var ids []protocol.TurnID
		for _, run := range runs {
			ids = append(ids, run.Turn)
		}
		encoded, err := encode(ids)
		if err != nil {
			return err
		}
		s, turns := session.String(), string(encoded)
		for _, tc := range []struct {
			name, query string
			args        []any
			indexes     []string
		}{
			{"hydrate", historyPublicInputs, []any{turns}, []string{"agent_reference_messages"}},
			{"queue", historyQueueItems, []any{s}, []string{"SCAN agent_pending"}},
			{"recipients", historyRecipients, []any{s, 1 << 62, 6, 0}, []string{"INTEGER PRIMARY KEY", "conversation_turns_turn"}},
			{"retried child", retriedChildCandidates, []any{retriedChildPrefix}, []string{"agent_runs_status", "SEARCH s "}},
			{"active", historyActive, []any{s}, []string{"agent_runs_status"}},
			{"guidance", historyGuidance, []any{s, turns, ""}, []string{"agent_runs_joined"}},
			{"missing", firstVisibleBatch, []any{s, turns}, []string{"agent_events_turn", "agent_visibility"}},
			{"head", "SELECT " + historyEntryColumns + historyHeadRows, []any{s, turns, 1 << 62, 101}, []string{"agent_events_turn", "sequence>=?", "agent_visibility"}},
		} {
			rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tc.query, tc.args...)
			if err != nil {
				return err
			}
			var plan []string
			for rows.Next() {
				var a, b, c int
				var detail string
				if err = rows.Scan(&a, &b, &c, &detail); err != nil {
					rows.Close()
					return err
				}
				plan = append(plan, detail)
			}
			if err = rows.Err(); err != nil {
				return err
			}
			text := strings.Join(plan, "\n")
			for _, index := range tc.indexes {
				if !strings.Contains(text, index) {
					return fmt.Errorf("%s missing %q: %s", tc.name, index, text)
				}
			}
			if tc.name == "recipients" && strings.Contains(text, "SORTER") {
				return fmt.Errorf("recipients sorted historical runs: %s", text)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkConversationSnapshotHistory(b *testing.B) {
	for _, count := range []int{10000, 50000, 100000} {
		b.Run(fmt.Sprintf("events=%d", count), func(b *testing.B) {
			storage, session := snapshotHistoryFixture(b, count, 10)
			for _, limit := range []uint16{20, 5, 0} {
				name, want, missing := fmt.Sprintf("turns=%d", limit), min(100, int(limit)*10), 0
				if limit == 0 {
					name, want, missing = "opening", 32, 1
				}
				b.Run(name, func(b *testing.B) {
					ctx := b.Context()
					var samples []time.Duration
					b.ReportAllocs()
					if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
						for b.Loop() {
							start := time.Now()
							var snapshot protocol.ConversationSnapshot
							var err error
							if limit == 0 {
								snapshot, err = ReadOpeningConversationSnapshot(ctx, db, session, nil)
							} else {
								snapshot, err = ReadConversationSnapshot(ctx, db, session, limit, nil)
							}
							samples = append(samples, time.Since(start))
							if err != nil {
								return err
							}
							p := snapshot.Page
							if len(p.Entries) != want || p.Entries[len(p.Entries)-1].Sequence != uint64(count) || p.NextBefore == nil || len(snapshot.Missing) != missing {
								return fmt.Errorf("unexpected snapshot: %d entries, %d missing", len(p.Entries), len(snapshot.Missing))
							}
						}
						return nil
					}); err != nil {
						b.Fatal(err)
					}
					slices.Sort(samples)
					for _, p := range []int{50, 95} {
						b.ReportMetric(float64(samples[(p*len(samples)-1)/100])/float64(time.Millisecond), fmt.Sprintf("p%d-ms", p))
					}
				})
			}
		})
	}
}
