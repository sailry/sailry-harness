package store

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func seedActivityBenchmark(tb testing.TB, otherSessions, turnsPerOther, targetTurns int, titled bool) (*Store, protocol.SessionID) {
	tb.Helper()
	storage, node, session, firstTurn, now := agentHistoryFixture(tb, protocol.WorkModeCode)
	ctx := tb.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if _, _, err := FinishTurn(ctx, db, firstTurn, protocol.ConversationStatusCompleted, nil, now.Add(time.Second)); err != nil {
			return err
		}
		if titled {
			titleBody, err := encode("Benchmark session title")
			if err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,?2,?3)", session.ID.String(), sessionTitleKey, titleBody); err != nil {
				return err
			}
		}
		var configBody, rolesBody []byte
		if err := db.QueryRowContext(ctx, "SELECT config,roles FROM session_revisions WHERE session=?1 AND revision=1", session.ID.String()).Scan(&configBody, &rolesBody); err != nil {
			return err
		}
		worktree := session.Worktree
		for s := range otherSessions {
			otherID := protocol.NewSessionID()
			if _, err := db.ExecContext(ctx, "INSERT INTO sessions(id,project,worktree,revision,state) VALUES(?1,NULL,?2,1,'active')", otherID.String(), worktree.String()); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO session_revisions(session,revision,worktree,config,roles,profile) VALUES(?1,1,?2,?3,?4,NULL)", otherID.String(), worktree.String(), configBody, rolesBody); err != nil {
				return err
			}
			other := session
			other.ID = otherID
			for j := range turnsPerOther {
				ts := now.Add(time.Duration(s*turnsPerOther+j+2) * time.Millisecond)
				turnID, err := delegationFixtureParent(ctx, db, node, other, ts)
				if err != nil {
					return err
				}
				if _, _, err := FinishTurn(ctx, db, turnID, protocol.ConversationStatusCompleted, nil, ts.Add(time.Millisecond)); err != nil {
					return err
				}
			}
		}
		for j := 0; j < targetTurns; j++ {
			ts := now.Add(time.Duration(otherSessions*turnsPerOther+j+10) * time.Millisecond)
			turnID, err := delegationFixtureParent(ctx, db, node, session, ts)
			if err != nil {
				return err
			}
			if j < targetTurns-1 {
				if err := queueFixtureInput(ctx, db, session.ID, turnID, ts); err != nil {
					return err
				}
				if _, _, err := FinishTurn(ctx, db, turnID, protocol.ConversationStatusCompleted, nil, ts.Add(time.Millisecond)); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		tb.Fatal(err)
	}
	return storage, session.ID
}

func TestReadActivityAvoidsAgentRunsFullScan(t *testing.T) {
	t.Parallel()
	storage, sessionID := seedActivityBenchmark(t, 2, 2, 2, true)
	ctx := t.Context()
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		act, err := readActivity(ctx, db, sessionID)
		if err != nil {
			return err
		}
		if act.Run == nil || act.Run.Status != protocol.ConversationStatusRunning {
			return fmt.Errorf("expected running activity, got %+v", act)
		}
		if act.Title != "Benchmark session title" {
			return fmt.Errorf("title = %q, want %q", act.Title, "Benchmark session title")
		}
		if act.Background != 0 || act.Waiting != nil {
			return fmt.Errorf("unexpected activity background/waiting: %+v", act)
		}
		for _, query := range []string{activeActivityRun, recentActivityRun, localActivityRun, inactiveActivityRun} {
			rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, sessionID.String())
			if err != nil {
				return err
			}
			defer rows.Close()
			var plan []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
					return err
				}
				plan = append(plan, detail)
				if strings.HasPrefix(detail, "SCAN agent_runs") {
					return fmt.Errorf("readActivity regressed to full table scan of agent_runs: %v", plan)
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
			if query == localActivityRun {
				text := strings.Join(plan, " ")
				if !strings.Contains(text, "turns_session") || strings.Contains(text, "SORTER") || !strings.Contains(text, "conversation_turns_turn") {
					return fmt.Errorf("old session lookup lost indexed reverse order: %v", plan)
				}
			}
			if query == recentActivityRun && !strings.Contains(strings.Join(plan, " "), "INTEGER PRIMARY KEY") {
				return fmt.Errorf("recent run lookup missed admission order: %v", plan)
			}
			if query == activeActivityRun && !strings.Contains(strings.Join(plan, " "), "agent_runs_status") {
				return fmt.Errorf("active run lookup missed status index: %v", plan)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRecentActivityPreservesMembershipAndQueuePriority(t *testing.T) {
	storage, session := snapshotHistoryFixture(t, 80, 1)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for _, queued := range []int{0, 1, 63, 64, 79, 80} {
			if _, err := db.ExecContext(ctx, `UPDATE agent_runs SET body=json_set(body,'$.status','queued') WHERE turn IN (SELECT id FROM turns ORDER BY rowid DESC LIMIT ?1)`, queued); err != nil {
				return err
			}
			want, err := readBody[protocol.ConversationRun](ctx, db, inactiveActivityRun, session.String())
			if err != nil {
				return err
			}
			got, err := readActivity(ctx, db, session)
			if err != nil {
				return err
			}
			if got.Run == nil || want == nil || got.Run.Turn != want.Turn {
				return fmt.Errorf("%d queued: got %v want %v", queued, got.Run, want)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkIdleActivity(b *testing.B) {
	for _, turns := range []int{10, 300, 3000} {
		b.Run(fmt.Sprint(turns), func(b *testing.B) {
			storage, session := snapshotHistoryFixture(b, turns, 1)
			ctx := b.Context()
			if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
				b.ReportAllocs()
				for b.Loop() {
					act, err := readActivity(ctx, db, session)
					if err != nil {
						return err
					}
					if act.Run == nil || act.Run.Status != protocol.ConversationStatusCompleted {
						return fmt.Errorf("expected completed activity, got %+v", act)
					}
				}
				return nil
			}); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkReadActivity(b *testing.B) {
	for _, tc := range []struct {
		name          string
		titled        bool
		others, turns int
	}{
		{"titled", true, 40, 10},
		{"untitled", false, 40, 10},
		{"long_active", true, 0, 300},
	} {
		b.Run(tc.name, func(b *testing.B) {
			storage, sessionID := seedActivityBenchmark(b, tc.others, 25, tc.turns, tc.titled)
			ctx := b.Context()
			b.ResetTimer()
			b.ReportAllocs()
			if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
				for b.Loop() {
					got, err := readActivity(ctx, db, sessionID)
					if err != nil {
						return err
					}
					if got.Run == nil || got.Run.Status != protocol.ConversationStatusRunning {
						return fmt.Errorf("unexpected activity: %+v", got)
					}
				}
				return nil
			}); err != nil {
				b.Fatal(err)
			}
		})
	}
}
