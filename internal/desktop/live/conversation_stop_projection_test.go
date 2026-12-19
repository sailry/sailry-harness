package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestImmediateStopQueueOnlyUntilRecorded(t *testing.T) {
	turn := protocol.TurnID{1}
	state := client.ConversationState{Connected: true}
	page := &state.Snapshot.Page
	page.Runs = []protocol.ConversationRun{{Turn: turn, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusCancelled}}
	page.Queue.Items = []protocol.ConversationPending{{Turn: turn, Kind: protocol.ConversationRunKindTask, Preview: "retry"}}
	if turns, _, _, queue := Conversation(state); len(turns) != 0 || len(queue) != 1 {
		t.Fatalf("unrecorded stop: %d turns, %d queued", len(turns), len(queue))
	}
	page.Queue.Items = nil
	if turns, _, _, _ := Conversation(state); len(turns) != 0 {
		t.Fatal("removing the queued input exposed an empty stop")
	}
	page.Runs[0].Error = &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "unknown"}
	if turns, _, _, _ := Conversation(state); len(turns) != 1 {
		t.Fatal("lost the stop diagnostic")
	}
	page.Runs[0].Error = nil
	page.Entries = []protocol.ConversationEntry{{Turn: turn, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "recorded"}}}}
	if turns, _, _, queue := Conversation(state); len(turns) != 1 || turns[0].User != "recorded" || len(queue) != 0 {
		t.Fatal("lost a recorded stop")
	}
}
