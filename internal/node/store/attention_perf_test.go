package store

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Put the target outside the global suffix without changing its own history.
func oldActivityFixture(tb testing.TB, turns int) (*Store, protocol.SessionID) {
	storage, id := snapshotHistoryFixture(tb, turns, 1)
	ctx := tb.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for range 65 {
			other := protocol.NewSessionID().String()
			for _, query := range []string{
				`INSERT INTO sessions(id,project,worktree,revision,state) SELECT ?1,project,worktree,revision,state FROM sessions WHERE id=?2`,
				`INSERT INTO session_revisions(session,revision,worktree,config,roles,profile) SELECT ?1,revision,worktree,config,roles,profile FROM session_revisions WHERE session=?2`,
			} {
				if _, err := db.ExecContext(ctx, query, other, id.String()); err != nil {
					return err
				}
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO turns(id,kind,plugins,session,revision,request,caller) SELECT ?3,kind,plugins,?1,revision,request,caller FROM turns WHERE session=?2 LIMIT 1`, other, id.String(), protocol.NewTurnID().String()); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		tb.Fatal(err)
	}
	return storage, id
}

func TestOldActivitySkipsRewoundAndJoinedTurns(t *testing.T) {
	storage, id := oldActivityFixture(t, 80)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for _, query := range []string{
			`DELETE FROM conversation_turns WHERE turn=(SELECT id FROM turns WHERE session=?1 ORDER BY rowid DESC LIMIT 1)`,
			`UPDATE agent_runs SET body=json_set(body,'$.joined',(SELECT id FROM turns WHERE session=?1 ORDER BY rowid LIMIT 1)) WHERE turn=(SELECT id FROM turns WHERE session=?1 ORDER BY rowid DESC LIMIT 1 OFFSET 1)`,
			`UPDATE agent_runs SET body=json_set(body,'$.status','queued') WHERE turn=(SELECT id FROM turns WHERE session=?1 ORDER BY rowid DESC LIMIT 1 OFFSET 2)`,
		} {
			if _, err := db.ExecContext(ctx, query, id.String()); err != nil {
				return err
			}
		}
		want, err := readBody[protocol.ConversationRun](ctx, db, inactiveActivityRun, id.String())
		if err != nil {
			return err
		}
		got, err := readActivity(ctx, db, id)
		if err != nil {
			return err
		}
		if want == nil || got.Run == nil || got.Run.Turn != want.Turn || got.Run.Status != protocol.ConversationStatusCompleted {
			return fmt.Errorf("old activity = %+v, want %+v", got.Run, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkOldSessionAttention(b *testing.B) {
	for _, count := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			storage, id := oldActivityFixture(b, count)
			ctx := b.Context()
			for _, titled := range []bool{false, true} {
				if titled {
					if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
						_, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO agent_state(owner,key,body) VALUES(?1,?2,?3)`, id.String(), sessionTitleKey, []byte(`"Title"`))
						return err
					}); err != nil {
						b.Fatal(err)
					}
				}
				b.Run(fmt.Sprintf("title=%t", titled), func(b *testing.B) {
					var input protocol.CommandSetSessionReadPayload
					if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
						v, err := ReadSession(ctx, db, id)
						input = protocol.CommandSetSessionReadPayload{Session: id, Read: v.Activity.Attention.Unread, ExpectedRevision: v.Activity.Attention.Revision}
						return err
					}); err != nil {
						b.Fatal(err)
					}
					var def, activity, callback, tail time.Duration
					b.ResetTimer()
					for range b.N {
						if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
							start := time.Now()
							if _, err := readSessionDefinition(ctx, db, id); err != nil {
								return err
							}
							def += time.Since(start)
							start = time.Now()
							_, err := readActivity(ctx, db, id)
							activity += time.Since(start)
							return err
						}); err != nil {
							b.Fatal(err)
						}
						var end time.Time
						if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
							start := time.Now()
							_, changes, err := setSessionRead(ctx, db, input)
							end = time.Now()
							callback += end.Sub(start)
							if err == nil && len(changes) != 1 {
								return fmt.Errorf("no change")
							}
							return err
						}); err != nil {
							b.Fatal(err)
						}
						tail += time.Since(end)
						input.Read = !input.Read
						input.ExpectedRevision++
					}
					b.StopTimer()
					for name, value := range map[string]time.Duration{"definition": def, "activity": activity, "callback": callback, "post_callback": tail} {
						b.ReportMetric(float64(value.Microseconds())/float64(b.N), name+"-us/op")
					}
				})
			}
		})
	}
}
