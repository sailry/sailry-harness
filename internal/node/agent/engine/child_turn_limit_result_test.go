package engine

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestParentReceivesChildTurnLimitHandoff(t *testing.T) {
	t.Parallel()
	const finding = "Checked the parser; the writer still needs verification."
	longHandoff := finding + strings.Repeat("界", 6000)
	for _, tc := range []struct {
		name       string
		background bool
		handoff    string
	}{
		{"foreground", false, longHandoff},
		{"background", true, longHandoff},
		{"legacy note without response", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, parent := delegationFixture(t)
			spawn := saveDelegationCall(t, f, parent, "limited", tc.background)
			admitted := f.r.spawnChild(parent, spawn, spawn.Arguments)
			if admitted.Failure != nil {
				t.Fatal(admitted.Failure)
			}
			ids := admitted.Value.(map[string]any)
			session, turn := ids["session"].(protocol.SessionID), ids["turn"].(protocol.TurnID)
			now := f.r.clock.Now()
			// Exercise the parent independently of the child's inference budget:
			// persist the actual final reply before the separate runtime note.
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				if _, err := store.ReleaseChildren(f.ctx, db, parent.inv.Run.Turn, []protocol.TurnID{turn}); err != nil {
					return err
				}
				child, _, err := store.ClaimChild(f.ctx, db, turn, now)
				if err != nil {
					return err
				}
				if child == nil {
					return errors.New("child was not ready to claim")
				}
				if _, _, err := store.AppendCanonical(f.ctx, db, session, inputRecord(turn, child.Message, f.r)); err != nil {
					return err
				}
				if tc.handoff != "" {
					reply := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
						canonical.Block{Index: 0, Kind: "thinking", Data: &canonical.Thinking{Text: "Private deliberation"}}, canonical.Text(1, tc.handoff)), now)
					reply.Provenance.Author = "assistant"
					if _, _, err := store.AppendCanonical(f.ctx, db, session, reply); err != nil {
						return err
					}
				}
				note := canonical.NewRecord(turn, "operation", &canonical.Operation{Kind: "note", Data: &canonical.Note{Note: canonical.OperationNote{Kind: "turn_limit"}}}, now)
				note.Provenance.Author = "system"
				note.Metadata.Runtime = &canonical.Runtime{UserVisible: true, Notes: &canonical.OperationNotes{TurnLimit: true}}
				if _, _, err := store.AppendCanonical(f.ctx, db, session, note); err != nil {
					return err
				}
				_, _, err = store.FinishTurn(f.ctx, db, turn, protocol.ConversationStatusCompleted, nil, now)
				return err
			}); err != nil {
				t.Fatal(err)
			}

			var delivered bool
			var err error
			if tc.background {
				delivered, err = f.r.deliverBackground(parent, false)
			} else {
				delivered, err = f.r.foregroundStep(parent, true)
			}
			if !delivered || err != nil {
				t.Fatalf("callback delivery: delivered=%t err=%v", delivered, err)
			}
			result := mustHaveCallback(t, f.state().Records, session, turn, protocol.ConversationBackgroundOutcomeCompleted)
			args, _ := json.Marshal(map[string]any{"session": session, "turn": turn})
			wait := f.r.waitChild(parent, canonical.ToolRequest{ID: "read handoff", Name: "wait_agent", Arguments: args})
			value, ok := wait.Value.(map[string]any)
			if wait.Failure != nil || !ok || value["session"] != session || value["turn"] != turn || value["partial"] != true || value["turn_limit"] != store.ChildTurnLimitSummary {
				t.Fatal("wait_agent did not report the original child execution as partial", wait.Failure)
			}
			full, ok := value["response"].(*string)
			if !ok || result.Notice.Summary == nil {
				t.Fatal("missing response field or public notice summary")
			}
			if tc.handoff == "" {
				if full != nil || result.Response != nil || *result.Notice.Summary != store.ChildTurnLimitSummary {
					t.Fatal("a note without assistant text should deliver only the original fallback")
				}
				return
			}
			if full == nil || *full != tc.handoff || !result.ResponseTruncated || result.ResponseBytes == nil || *result.ResponseBytes != uint64(len(tc.handoff)) {
				t.Fatal("wait_agent must retain the full handoff even when the callback truncates it")
			}
			if result.Response == nil || !strings.HasPrefix(tc.handoff, *result.Response) || len(*result.Response) > 16384 || len(*result.Response) < 16384-utf8.UTFMax+1 {
				t.Fatal("callback lost its bounded UTF-8 handoff prefix")
			}
			summary := *result.Notice.Summary
			if len(summary) > 512 || !strings.Contains(summary, finding) || !strings.Contains(summary, "Partial") || !strings.Contains(summary, "guide_agent") {
				t.Fatalf("public summary lost the partial finding or continuation guidance: %q", summary)
			}
		})
	}
}
