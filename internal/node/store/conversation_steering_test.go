package store

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSteeredToolProjection(t *testing.T) {
	const msg = "Tool call did not start before queued guidance redirected the turn"
	block := func(index uint64, id, code, message string) canonical.Block {
		body, _ := json.Marshal(map[string]any{"code": -32000, "message": message, "data": map[string]string{"code": code, "message": message}})
		return canonical.Block{Index: index, Kind: "tool_response", Data: &canonical.ToolResponse{ID: id, Name: "read_file", Format: canonical.MCPError, Status: canonical.ToolErrorStatus, Result: canonical.Payload{Value: body}}}
	}
	record := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.User,
		block(0, "skip", "cancelled", msg), block(1, "stop", "cancelled", "Tool call did not start before the turn ended"),
		block(2, "unknown", "outcome_unknown", msg), block(3, "fail", "internal", "failure")), time.Now())
	record.Provenance.Author = "tool"
	before, _ := json.Marshal(record)
	for _, stored := range []bool{false, true} {
		var resolve func(canonical.Block) (*rawAgentTool, error)
		if stored {
			resolve = func(b canonical.Block) (*rawAgentTool, error) {
				if b.Index == 0 {
					t.Fatal("resolved skipped tool details")
				}
				return rawTool(record, b), nil
			}
		}
		entry, err := canonicalEntry(record, 1, resolve)
		if err != nil || len(entry.Parts) != 4 {
			t.Fatal(entry, err)
		}
		marker, err := json.Marshal(entry.Parts[0])
		if err != nil || entry.Parts[0].Kind != "resource" || !bytes.Contains(marker, []byte(`"type":"tool_skipped"`)) || !bytes.Contains(marker, []byte(`"id":"skip"`)) || bytes.Contains(marker, []byte("message")) {
			t.Fatal(string(marker), err)
		}
		for _, p := range entry.Parts[1:] {
			if p.Kind != "tool_result" || p.Data.(*protocol.ConversationPartToolResultPayload).Summary.Failure == nil {
				t.Fatalf("lost real failure: %+v", p)
			}
		}
		normal, err := rawTool(record, record.Message().Content[0]).part()
		if err != nil {
			t.Fatal(err)
		}
		original, _ := json.Marshal(normal)
		if len(marker) >= len(original) {
			t.Fatal("expected smaller projection")
		}
		t.Logf("projected part: %d -> %d bytes", len(original), len(marker))
	}
	after, _ := json.Marshal(record)
	if !bytes.Equal(before, after) {
		t.Fatal("canonical history changed")
	}
}
