package live

import (
	"fmt"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func streamingToolState(n int) client.ConversationState {
	s := fragmentedSnapshot(protocol.NodeID{1}, protocol.SessionID{2}, 0, 0)
	run := &s.Page.Runs[0]
	run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
	for i := range n {
		id := fmt.Sprintf("read-%d", i)
		result := transcriptResult(id, "read_file")
		result.Data.(protocol.ConversationPartToolResultPayload).Summary.HasDetails = true
		s.Page.Entries = append(s.Page.Entries,
			protocol.ConversationEntry{Turn: run.Turn, ID: id, Author: "assistant", Sequence: uint64(2*i + 2), Parts: []protocol.ConversationPart{transcriptTool(id, "read_file")}},
			protocol.ConversationEntry{Turn: run.Turn, ID: "result-" + id, Author: "tool", Sequence: uint64(2*i + 3), Parts: []protocol.ConversationPart{result}},
		)
	}
	s.Drafts = []protocol.ConversationDraft{{Turn: run.Turn, ID: "draft", Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Review"}}}}
	return client.ConversationState{Connected: true, Snapshot: s}
}

func TestToolDetailIndexAcrossDraftPublications(t *testing.T) {
	r := &Runtime{}
	state := streamingToolState(1)
	page := &state.Snapshot.Page
	id := page.Session
	key := toolCallKey(page.Entries[1].ID, 0)
	result := page.Entries[2].Parts[0].Data.(protocol.ConversationPartToolResultPayload)
	result.Summary.Task = new("command:" + (protocol.RequestID{1}).String())
	p := r.prepareConversation(id, state, "en")
	history := p.details[key].historical
	if history == nil || history.Session != id || p.view.Turns[0].Reply.Blocks[0].Calls[0].BackgroundDetail == nil {
		t.Fatal("missing historical command binding")
	}
	state.Snapshot.Sequence++
	state.Connected = false
	state.Snapshot.Drafts = slices.Clone(state.Snapshot.Drafts)
	state.Snapshot.Drafts[0].Parts = []protocol.ConversationPart{{Kind: "text", Data: "Review complete"}}
	next := r.prepareConversationWith(id, state, "en", p)
	if next.details[key].historical != history || next.view.Turns[0].Reply.Blocks[0].Calls[0].BackgroundDetail != nil {
		t.Fatal("draft should reuse page facts without retaining a connected loader")
	}
	origin := protocol.SessionID{3}
	page.Runs = slices.Clone(page.Runs)
	page.Runs[0].Origin = &origin
	state.Connected = true
	p = r.prepareConversationWith(id, state, "en", next)
	if src := p.details[key]; src.owner != origin || src.historical == nil || src.historical.Session != origin {
		t.Fatal("retained the previous command owner")
	}
	page.Entries = slices.Clone(page.Entries)
	summary := *result.Summary
	summary.Revision = "replacement"
	result.Summary = &summary
	page.Entries[2].Parts = []protocol.ConversationPart{{Kind: "tool_result", Data: result}}
	next = r.prepareConversationWith(id, state, "en", p)
	if next.view.Turns[0].Reply.Blocks[0].Calls[0].DetailRevision != "replacement" || p.details[key].ref.Revision == "replacement" {
		t.Fatal("page replacement at the same revision lost the new or previous result")
	}
}

func BenchmarkPrepareToolStream(b *testing.B) {
	for _, n := range []int{32, 512} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r := &Runtime{}
			state := streamingToolState(n)
			id := state.Snapshot.Page.Session
			p := r.prepareConversation(id, state, "en")
			b.ReportAllocs()
			for b.Loop() {
				state.Snapshot.Sequence++
				p = r.prepareConversationWith(id, state, "en", p)
			}
			if calls := p.view.Turns[0].Reply.Blocks[0].Calls; len(calls) != 1 || calls[0].Load == nil || calls[0].DetailRevision != "read-0-result" {
				b.Fatal("missing tool details")
			}
		})
	}
}
