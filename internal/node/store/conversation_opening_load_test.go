package store

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Hold the visible suffix fixed while varying the number of files and tool
// calls behind it. Measure a reopened database, not fixture creation.
func BenchmarkOpeningWorkload(b *testing.B) {
	for _, tc := range []struct{ files, calls int }{{0, 16}, {2000, 16}, {0, 1024}} {
		b.Run(fmt.Sprintf("files=%d,calls=%d", tc.files, tc.calls), func(b *testing.B) {
			storage, _, s, turn, now := agentHistoryFixture(b, protocol.WorkModeCode)
			ctx := b.Context()
			if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				interaction, err := addActivityFixtureInteraction(ctx, db, turn, now, true)
				if err != nil {
					return err
				}
				parent := protocol.NewCheckpointID()
				for i := range tc.files {
					body, err := encode(checkpointRecord{Worktree: s.Worktree, Path: fmt.Sprintf("file-%d.go", i), After: checkpointVersion("after")})
					if err != nil {
						return err
					}
					if i == 0 {
						_, err = db.ExecContext(ctx, `INSERT INTO file_checkpoints(id,turn,approval,body,after_text) VALUES(?1,?2,?3,?4,'after')`, parent.String(), turn.String(), interaction.approval.String(), body)
					} else {
						_, err = db.ExecContext(ctx, `INSERT INTO file_checkpoint_entries(id,checkpoint,position,body,after_text) VALUES(?1,?2,?3,?4,'after')`, protocol.NewCheckpointID().String(), parent.String(), i, body)
					}
					if err != nil {
						return err
					}
				}
				insert, err := db.PrepareContext(ctx, `INSERT INTO agent_events(session,id,turn,body) VALUES(?1,?2,?3,?4)`)
				if err != nil {
					return err
				}
				defer insert.Close()
				for i := range tc.calls {
					if i == max(0, tc.calls-32) {
						r := perfHistoryRecord(turn, now, 32*i+2, 32*tc.calls, 0)
						body, err := encode(r)
						if err != nil {
							return err
						}
						if _, err = insert.ExecContext(ctx, s.ID.String(), r.ID, turn.String(), body); err != nil {
							return err
						}
					}
					for j := range 2 {
						r := perfHistoryRecord(turn, now, 32*i+j, 32*tc.calls, 24<<10)
						body, err := encode(r)
						if err != nil {
							return err
						}
						if _, err = insert.ExecContext(ctx, s.ID.String(), r.ID, turn.String(), body); err != nil {
							return err
						}
					}
				}
				_, err = db.ExecContext(ctx, `INSERT OR IGNORE INTO conversation_events(session,sequence) SELECT session,sequence FROM agent_events WHERE session=?1`, s.ID.String())
				return err
			}); err != nil {
				b.Fatal(err)
			}
			path := storage.Node.Path()
			if err := storage.Node.Close(); err != nil {
				b.Fatal(err)
			}
			var preview, stats, concurrent time.Duration
			var texts int
			for b.Loop() {
				b.StopTimer()
				h, err := OpenHandle(ctx, path)
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				err = h.Read(ctx, func(db *sql.Conn) error {
					snap, err := ReadOpeningConversationSnapshot(ctx, db, s.ID, nil)
					if err == nil && len(snap.Page.Entries) != 32 {
						return fmt.Errorf("unexpected entry count %d", len(snap.Page.Entries))
					}
					return err
				})
				b.StopTimer()
				if err != nil {
					b.Fatal(err)
				}
				start := time.Now()
				if err = h.Read(ctx, func(db *sql.Conn) error {
					p, err := readOpeningPreview(ctx, db, s.ID, 3)
					texts = len(p.Page.Entries)
					return err
				}); err != nil {
					b.Fatal(err)
				}
				preview += time.Since(start)
				start = time.Now()
				done := make(chan error, 1)
				go func() {
					done <- h.Read(ctx, func(db *sql.Conn) error {
						_, err := ReadAgentStatistics(ctx, db, s.ID)
						return err
					})
				}()
				err = h.Read(ctx, func(db *sql.Conn) error {
					_, err := ReadOpeningConversationSnapshot(ctx, db, s.ID, nil)
					return err
				})
				concurrent += time.Since(start)
				if statErr := <-done; statErr != nil {
					b.Fatal(statErr)
				}
				if err != nil {
					b.Fatal(err)
				}
				stats += time.Since(start)
				if err = h.Close(); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
			b.ReportMetric(float64(preview)/float64(time.Millisecond)/float64(b.N), "preview-ms")
			b.ReportMetric(float64(texts), "preview-rows")
			b.ReportMetric(float64(stats)/float64(time.Millisecond)/float64(b.N), "both-ms")
			b.ReportMetric(float64(concurrent)/float64(time.Millisecond)/float64(b.N), "concurrent-open-ms")
		})
	}
}
