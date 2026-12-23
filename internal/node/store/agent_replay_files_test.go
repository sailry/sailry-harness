package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func TestReplayKeepsFileRevisionAfterHandoff(t *testing.T) {
	t.Parallel()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	raw := []byte(`{"kind":"file_lines","data":{"path":"a.go","revision":"observed","lines":[{"number":1,"text":"` + strings.Repeat("source", 8192) + `"}]}}`)
	raw, err := encode(agentJSON(raw))
	if err != nil {
		t.Fatal(err)
	}
	response := canonical.ToolResponse{ID: "read", Name: "read_file", Status: canonical.ToolSuccess, Revision: fmt.Sprintf("%x", blake3.Sum256(raw)), Result: canonical.Payload{Value: raw}}
	result := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Block{Kind: "tool_response", Data: &response}), now)
	result.Provenance.Author = "tool"
	checkpoint := canonical.NewRecord(turn, "compaction", &canonical.Compaction{
		Boundary: result.ID, Summary: canonical.NewMessage(canonical.User, canonical.Text(0, "summary")), Start: now, End: now,
	}, now)
	find := func(s AgentState) *canonical.ToolResponse {
		for _, record := range s.Records {
			if record.ID == result.ID {
				return record.Message().Content[0].Data.(*canonical.ToolResponse)
			}
		}
		return nil
	}
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for _, record := range []canonical.Record{result, checkpoint} {
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
		}
		active, err := ExtendAgentReplayState(ctx, db, session.ID, AgentState{})
		if err != nil {
			return err
		}
		if !bytes.Equal(find(active).Result.Value, raw) {
			return fmt.Errorf("lost an active turn result")
		}
		if _, _, err = FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		queued, err := admitCredentialClaim(ctx, db, storage, node, node, session, now)
		if err != nil {
			return err
		}
		msg := canonical.NewRecord(queued.ID, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "next")), now)
		msg.Provenance.Author = "user"
		if _, _, err = AppendCanonical(ctx, db, session.ID, msg); err != nil {
			return err
		}
		for _, prev := range []AgentState{active, {}} {
			replay, err := ExtendAgentReplayState(ctx, db, session.ID, prev)
			if err != nil {
				return err
			}
			got := find(replay)
			if got.Revision != response.Revision || got.ID != response.ID || string(got.Result.Value) != `{"kind":"file_lines","data":{"path":"a.go","revision":"observed"}}` {
				return fmt.Errorf("did not retain just the file receipt (%d bytes)", len(got.Result.Value))
			}
			saved := uint64(len(raw) - len(got.Result.Value))
			if replay.ReplayBytes()+saved != replay.HistoryBytes || !bytes.Equal(find(active).Result.Value, raw) {
				return fmt.Errorf("bad accounting or shared snapshot changed")
			}
			full, _, err := ExtendAgentState(ctx, db, session.ID, replay)
			if err != nil {
				return err
			}
			if !bytes.Equal(find(full).Result.Value, raw) || full.HistoryBytes != replay.HistoryBytes {
				return fmt.Errorf("lost original tool output")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestReplayFileReceiptsPreserveOtherResults(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a", 4096)
	for _, tc := range []struct {
		name, kind string
		keep       bool
	}{
		{"read_file", "file_lines", true}, {"read_file", "file_content", true}, {"edit_file", "file_written", true}, {"write_file", "file_written", true},
		{"read_file", "file_changes", false}, {"plugin", "file_lines", false}, {"read_file", "other", false},
	} {
		t.Run(tc.name+"-"+tc.kind, func(t *testing.T) {
			result := canonical.ToolResponse{Name: tc.name, Status: canonical.ToolSuccess, Result: canonical.Payload{Value: []byte(`{"kind":"` + tc.kind + `","data":{"path":"file","revision":"v1","text":"` + text + `"}}`)}}
			if got := replayToolReceipt(&result); (got != nil) != tc.keep {
				t.Fatalf("unexpected receipt size: %d", len(got))
			}
			result.Status = canonical.ToolErrorStatus
			if replayToolReceipt(&result) != nil {
				t.Fatal("changed a failure")
			}
			result.Status = canonical.ToolSuccess
			result.Result.Assets = []canonical.BinarySlot{{Pointer: "/data/text"}}
			if replayToolReceipt(&result) != nil {
				t.Fatal("lost an asset slot")
			}
		})
	}
}
