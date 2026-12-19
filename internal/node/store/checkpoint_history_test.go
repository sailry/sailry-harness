package store

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCheckpointHistoryEmptyPages(t *testing.T) {
	t.Parallel()
	storage, id := seedActivityBenchmark(t, 1, 1, 3, false)
	ctx := t.Context()
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		if _, err := readCheckpointHistory(ctx, db, id, nil, 0); err == nil {
			return fmt.Errorf("accepted zero limit")
		}
		if _, err := readCheckpointHistory(ctx, db, protocol.NewSessionID(), nil, 1); err == nil {
			return fmt.Errorf("accepted unknown session")
		}
		var foreign string
		if err := db.QueryRowContext(ctx, "SELECT turn FROM conversation_turns WHERE session!=?1 LIMIT 1", id.String()).Scan(&foreign); err != nil {
			return err
		}
		turn, err := protocol.ParseTurnID(foreign)
		if err != nil {
			return err
		}
		if _, err := readCheckpointHistory(ctx, db, id, &turn, 1); err == nil {
			return fmt.Errorf("accepted foreign cursor")
		}
		var before *protocol.TurnID
		for i := range 2 {
			runs, next, err := historyRuns(ctx, db, id, before, 2)
			if err != nil {
				return err
			}
			h, err := readCheckpointHistory(ctx, db, id, before, 2)
			if err != nil {
				return err
			}
			p := h.Page
			revision, err := historyRevision(ctx, db, id)
			if err != nil {
				return err
			}
			if len(runs) != 2 || p.Session != id || p.Revision != revision || len(p.Entries) != 0 {
				return fmt.Errorf("invalid page %d: %+v", i, p)
			}
			if i == 0 && (next == nil || p.NextBefore == nil || *next != *p.NextBefore || len(p.Runs) != 1 || p.Runs[0].Turn != *next || p.Runs[0].Sequence != runs[0].Sequence) {
				return fmt.Errorf("lost page boundary: %+v", p)
			}
			if i == 1 && (p.NextBefore != nil || len(p.Runs) != 0) {
				return fmt.Errorf("unexpected last page: %+v", p)
			}
			before = p.NextBefore
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Neither body is needed to discover that this older turn has no checkpoints.
func BenchmarkOverviewHistory(b *testing.B) {
	storage, node, session, turn, now := agentHistoryFixture(b, protocol.WorkModeCode)
	ctx := b.Context()
	var cursor protocol.TurnID
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if _, err := appendActivityFixtureText(ctx, db, session.ID, turn, strings.Repeat("x", 512*1024), now); err != nil {
			return err
		}
		output := []byte(fmt.Sprintf("{\"output\":%q}", strings.Repeat("y", 2*1024*1024)))
		if _, err := appendActivityFixtureToolResult(ctx, db, session.ID, turn, output, now); err != nil {
			return err
		}
		if _, _, err := FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		var err error
		cursor, err = delegationFixtureParent(ctx, db, node, session, now)
		return err
	}); err != nil {
		b.Fatal(err)
	}
	for _, only := range []bool{false, true} {
		name := "full"
		if only {
			name = "checkpoints"
		}
		b.Run(name, func(b *testing.B) {
			cmd := protocol.Command{Kind: "read_conversation", Data: &protocol.CommandReadConversationPayload{Session: session.ID, Before: &cursor, Limit: 100, CheckpointsOnly: only}}
			b.ReportAllocs()
			for b.Loop() {
				if err := storage.Node.Read(b.Context(), func(db *sql.Conn) error {
					out, err := ReadAgentCommand(b.Context(), db, node, cmd)
					if err != nil {
						return err
					}
					p := out.Data.(protocol.ConversationHistory).Page
					if p.Session != session.ID || (len(p.Entries) == 0) != only || (len(p.Runs) == 0) != only {
						return fmt.Errorf("unexpected %s page", name)
					}
					return nil
				}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
