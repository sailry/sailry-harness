package client

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSkippedToolPairing(t *testing.T) {
	id := "same-id"
	call := protocol.ConversationPart{Kind: "tool_call", Data: &protocol.ConversationPartToolCallPayload{ID: &id, Name: "read_file"}}
	result := protocol.ConversationPart{Kind: "tool_result", Data: &protocol.ConversationPartToolResultPayload{ID: &id, Name: "read_file"}}
	skip := protocol.ConversationPart{Kind: "resource", Data: json.RawMessage(`{"type":"tool_skipped","id":"same-id","name":"read_file"}`)}
	entries := []protocol.ConversationEntry{
		{Turn: protocol.TurnID{1}, Author: "assistant", Parts: []protocol.ConversationPart{call}},
		{Turn: protocol.TurnID{1}, Author: "tool", Parts: []protocol.ConversationPart{result}},
		{Turn: protocol.TurnID{1}, Author: "assistant", Branch: "other", Parts: []protocol.ConversationPart{call}},
		{Turn: protocol.TurnID{2}, Author: "assistant", Parts: []protocol.ConversationPart{call}},
		{Turn: protocol.TurnID{1}, Author: "assistant", Parts: []protocol.ConversationPart{call}},
		{Turn: protocol.TurnID{1}, Author: "tool", Parts: []protocol.ConversationPart{skip}},
	}
	visible := VisibleToolEntries(entries)
	for _, i := range []int{0, 2, 3} {
		if visible[i].Parts[0].Kind != "tool_call" {
			t.Fatalf("removed unrelated entry %d", i)
		}
	}
	if visible[4].Parts[0].Kind != "resource" || entries[4].Parts[0].Kind != "tool_call" {
		t.Fatal("expected a view-only withdrawal")
	}
	entries[4].Parts = []protocol.ConversationPart{call, call}
	if VisibleToolEntries(entries)[4].Parts[0].Kind != "tool_call" {
		t.Fatal("ambiguous match removed")
	}
}
