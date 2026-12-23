package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func commandReplayFixture(t testing.TB, count, size int) (*Store, protocol.SessionID, AgentState) {
	t.Helper()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var active AgentState
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var boundary string
		for i := range count {
			id := fmt.Sprintf("cmd-%d", i)
			raw := []byte(`{"kind":"command_result","data":{"outcome":{"kind":"exited","data":0},"stdout":{"text":"` + id + strings.Repeat("a", size) + `","truncated":false},"stderr":{"text":"","truncated":false}}}`)
			raw, err := encode(agentJSON(raw))
			if err != nil {
				return err
			}
			response := canonical.ToolResponse{ID: id, Name: "run_command", Status: canonical.ToolSuccess, Revision: fmt.Sprintf("%x", blake3.Sum256(raw)), Result: canonical.Payload{Value: raw}}
			request := canonical.ToolRequest{ID: id, Name: response.Name, Arguments: []byte(`{"command":"echo test"}`)}
			call := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &request}), now)
			result := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Block{Kind: "tool_response", Data: &response}), now)
			call.Provenance.Author, result.Provenance.Author = "assistant", "tool"
			for _, rec := range []canonical.Record{call, result} {
				if _, _, err := AppendCanonical(ctx, db, session.ID, rec); err != nil {
					return err
				}
			}
			boundary = result.ID
		}
		checkpoint := canonical.NewRecord(turn, "compaction", &canonical.Compaction{
			Boundary: boundary, Summary: canonical.NewMessage(canonical.User, canonical.Text(0, "summary")), Start: now, End: now,
		}, now)
		if _, _, err := AppendCanonical(ctx, db, session.ID, checkpoint); err != nil {
			return err
		}
		var err error
		active, err = ExtendAgentReplayState(ctx, db, session.ID, AgentState{})
		if err != nil {
			return err
		}
		if _, _, err = FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		queued, err := admitCredentialClaim(ctx, db, storage, node, node, session, now)
		if err != nil {
			return err
		}
		claimed, _, err := ClaimNext(ctx, db, now)
		if err != nil || claimed == nil || claimed.Run.Turn != queued.ID {
			return fmt.Errorf("could not claim the next turn: %v", err)
		}
		msg := canonical.NewRecord(queued.ID, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "next")), now)
		msg.Provenance.Author = "user"
		_, _, err = AppendCanonical(ctx, db, session.ID, msg)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return storage, session.ID, active
}

func TestReplayCommandAfterHandoff(t *testing.T) {
	storage, session, active := commandReplayFixture(t, 1, 8192)
	ctx := t.Context()
	response := func(state AgentState) *canonical.ToolResponse {
		return state.Records[1].Message().Content[0].Data.(*canonical.ToolResponse)
	}
	original := response(active)
	if len(original.Result.Value) < 8192 {
		t.Fatal("trimmed active command")
	}
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		for _, prev := range []AgentState{active, {}} {
			replay, err := ExtendAgentReplayState(ctx, db, session, prev)
			if err != nil {
				return err
			}
			got := response(replay)
			if got.Revision != original.Revision || got.ID != original.ID || len(got.Result.Value) > 1024 || !bytes.Contains(got.Result.Value, []byte("outcome")) {
				return fmt.Errorf("invalid retained command receipt: %d bytes", len(got.Result.Value))
			}
			if replay.ReplayBytes()+uint64(len(original.Result.Value)-len(got.Result.Value)) != replay.HistoryBytes {
				return fmt.Errorf("invalid replay cost")
			}
			recovered, err := resolveAgentToolOutput(ctx, db, protocol.CommandReadToolOutputPayload{
				Turn:   replay.Records[len(replay.Records)-1].Turn,
				Output: protocol.ToolOutputOutputReference{Call: got.ID, Revision: got.Revision},
			})
			if err != nil || !bytes.Equal(recovered.Value, original.Result.Value) {
				return fmt.Errorf("could not recover superseded command output: %v", err)
			}
			full, _, err := ExtendAgentState(ctx, db, session, replay)
			if err != nil {
				return err
			}
			if len(original.Result.Value) < 8192 || !reflect.DeepEqual(response(full), original) || !reflect.DeepEqual(model.VisibleAnsweredRecords(full.Records), model.VisibleAnsweredRecords(replay.Records)) {
				return fmt.Errorf("changed the stored result, prior snapshot or model context")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkCompactedCommandReplay(b *testing.B) {
	storage, session, _ := commandReplayFixture(b, 64, 64<<10)
	ctx := b.Context()
	b.ReportAllocs()
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		var state AgentState
		for b.Loop() {
			var err error
			state, err = ExtendAgentReplayState(ctx, db, session, AgentState{})
			if err != nil {
				return err
			}
		}
		b.ReportMetric(float64(state.ReplayBytes()), "retained-encoded-B")
		return nil
	}); err != nil {
		b.Fatal(err)
	}
}

func TestReplayCommandKeepsFailuresAndStreamID(t *testing.T) {
	id := protocol.NewRequestID().String()
	raw := `{"kind":"command_result","data":{"outcome":{"kind":"exited","data":0},"stdout":{"text":"` + strings.Repeat("out", 1024) + `","truncated":false},"stderr":{"text":"","truncated":false}},"sailry_command":{"id":"` + id + `"}}`
	receipt := func(body string) []byte {
		return replayToolReceipt(&canonical.ToolResponse{ID: "call", Name: "run_command", Status: canonical.ToolSuccess, Revision: fmt.Sprintf("%x", blake3.Sum256([]byte(body))), Result: canonical.Payload{Value: []byte(body)}})
	}
	if got := receipt(raw); !bytes.Contains(got, []byte(id)) || len(got) > 1024 {
		t.Fatalf("missing command reference in %s", got)
	}
	for _, body := range []string{
		strings.Replace(raw, `"data":0`, `"data":1`, 1),
		strings.Replace(raw, "exited", "cancelled", 1),
		strings.Replace(raw, `"text":""`, `"text":"error"`, 1),
		strings.Replace(raw, `"stdout":`, `"notice":"timeout","stdout":`, 1),
		strings.Replace(raw, "command_result", "command_output", 1),
	} {
		if receipt(body) != nil {
			t.Fatal("trimmed a failure or pending command")
		}
	}
}
