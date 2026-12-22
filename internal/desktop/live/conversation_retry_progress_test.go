package live

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRetryProgressFollowsLatestVisibleAttempt(t *testing.T) {
	turn := protocol.TurnID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Page.Runs = []protocol.ConversationRun{{Turn: turn, Kind: "task", Status: "running"}}
	resource := func(data string) protocol.ConversationPart {
		return protocol.ConversationPart{Kind: "resource", Data: json.RawMessage(data)}
	}
	entry := func(id string, part protocol.ConversationPart) {
		snapshot.Page.Entries = append(snapshot.Page.Entries, protocol.ConversationEntry{ID: id, Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{part}})
	}
	entry("1", resource(`{"type":"model_retry","id":"previous","attempt":1,"limit":10,"delay_ms":20}`))
	entry("2", resource(`{"type":"model_retry","id":"current","attempt":1,"limit":10,"delay_ms":20}`))
	entry("3", resource(`{"type":"model_retry","id":"current","attempt":2,"limit":10,"delay_ms":20}`))
	check := func(progress string) {
		t.Helper()
		turns, _, _, _ := Conversation(client.ConversationState{Connected: true, Snapshot: snapshot})
		blocks := turns[0].Reply.Blocks
		if len(blocks) < 2 || blocks[0].Retry == nil || blocks[1].Retry == nil || blocks[0].Retry.Progress != "" ||
			blocks[1].Retry.Attempt != 2 || blocks[1].Retry.Progress != progress {
			t.Fatalf("want progress %q only on second request's latest attempt, got %+v", progress, blocks)
		}
		for _, b := range blocks[2:] {
			if b.Kind != conversation.TextBlock || b.Text != "Response" {
				t.Fatalf("progress surfaced as reply content: %+v", b)
			}
		}
	}
	stage := func(id string, attempt int, phase string, output ...protocol.ConversationPart) {
		progress := resource(fmt.Sprintf(`{"type":"model_retry_progress","id":%q,"attempt":%d,"phase":%q}`, id, attempt, phase))
		snapshot.Drafts = []protocol.ConversationDraft{{Turn: turn, ID: "answer", Author: "assistant", Parts: append([]protocol.ConversationPart{progress}, output...)}}
	}
	check("")
	stage("previous", 1, "sending")
	check("")
	stage("current", 1, "waiting")
	check("")
	stage("current", 2, "sending")
	check("chat_model_retry_sending")
	// Progress deltas accumulate on the same replacement draft.
	draft := &snapshot.Drafts[0]
	draft.Parts = append(draft.Parts, resource(`{"type":"model_retry_progress","id":"current","attempt":2,"phase":"waiting"}`),
		protocol.ConversationPart{Kind: "thinking", Data: ""})
	check("chat_model_retry_waiting")
	stage("current", 2, "receiving")
	check("chat_model_retry_receiving")
	thought := protocol.ConversationPart{Kind: "thinking", Data: "Private reasoning"}
	stage("current", 2, "waiting", thought)
	check("turn_thinking")
	response := protocol.ConversationPart{Kind: "text", Data: "Response"}
	stage("current", 2, "waiting", thought, response)
	check("turn_generating")
	snapshot.Page.Runs[0].Status = "completed"
	check("")
	snapshot.Page.Runs[0].Status = "running"
	snapshot.Drafts = nil
	check("")
	entry("4", response)
	stage("current", 2, "waiting")
	check("")
}
