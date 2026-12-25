package live

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func fragmentedSnapshot(node protocol.NodeID, id protocol.SessionID, chunks, size int) protocol.ConversationSnapshot {
	s := protocol.DefaultConversationSnapshot()
	s.Node, s.Sequence, s.Page = node, 10, cacheTestPage(id, 1, id.String())
	s.Page.Entries = s.Page.Entries[:1]
	chunk := strings.Repeat("x", size)
	for i := range chunks {
		s.Page.Entries = append(s.Page.Entries, protocol.ConversationEntry{ID: fmt.Sprintf("reply/%d", i), Turn: s.Page.Runs[0].Turn, Sequence: uint64(i + 2), Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: chunk}}})
	}
	return s
}

// Measure total cold-projection allocations, independent of desktop thread
// scheduling, for a fixed reply size and for an ordinary multi-turn history.
func BenchmarkTranscriptProjectionAllocations(b *testing.B) {
	node, id := protocol.NodeID{1}, protocol.SessionID{2}
	measure := func(b *testing.B, s protocol.ConversationSnapshot, wantTurns, wantReply int) {
		b.Helper()
		state := client.ConversationState{Connected: true, Snapshot: s}
		var rows []conversation.Turn
		b.ReportAllocs()
		for b.Loop() {
			rows, _, _, _, _ = projectTranscript(state, "en")
		}
		if len(rows) != wantTurns || len(rows[0].Reply.Blocks) != 1 || len(rows[0].Reply.Blocks[0].Text) != wantReply {
			b.Fatal("fixture did not project its expected transcript")
		}
	}
	const replyBytes = 128 << 10
	for _, chunks := range []int{1, 128, 1024} {
		b.Run(fmt.Sprintf("128KiB/%d-entries", chunks), func(b *testing.B) {
			measure(b, fragmentedSnapshot(node, id, chunks, replyBytes/chunks), 1, replyBytes)
		})
	}
	b.Run("1000-ordered-turns", func(b *testing.B) {
		s := protocol.DefaultConversationSnapshot()
		s.Node = node
		s.Page = protocol.DefaultConversationPage()
		s.Page.Session = id
		const turns = 1000
		for i := 1; i <= turns; i++ {
			turn := protocol.TurnID{byte(i), byte(i >> 8)}
			start, end := int64(2*i), int64(2*i+1)
			s.Page.Runs = append(s.Page.Runs, protocol.ConversationRun{Session: id, Turn: turn, Sequence: uint64(i), Revision: 1, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusCompleted, StartedMs: &start, FinishedMs: &end})
			for j, author := range []string{"user", "assistant"} {
				s.Page.Entries = append(s.Page.Entries, protocol.ConversationEntry{ID: fmt.Sprintf("%d/%s", i, author), Turn: turn, Sequence: uint64(2*i + j - 1), Author: author, Parts: []protocol.ConversationPart{{Kind: "text", Data: "Message"}}})
			}
		}
		measure(b, s, turns, len("Message"))
	})
}

// A growing draft reprojects a long, tool-heavy turn while the user reads it.
func BenchmarkTranscriptToolHistory(b *testing.B) {
	for _, n := range []int{10, 128, 512} {
		b.Run(fmt.Sprintf("%d-calls", n), func(b *testing.B) {
			s := fragmentedSnapshot(protocol.NodeID{1}, protocol.SessionID{2}, 0, 0)
			run := &s.Page.Runs[0]
			run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
			for i := range n {
				id := fmt.Sprintf("call_%d", i)
				var parts []protocol.ConversationPart
				if i%4 == 0 {
					parts = append(parts, protocol.ConversationPart{Kind: "text", Data: "Checking files"})
				}
				parts = append(parts, transcriptTool(id, "read_file"))
				result := transcriptResult(id, "read_file")
				s.Page.Entries = append(s.Page.Entries,
					protocol.ConversationEntry{Turn: run.Turn, ID: id, Author: "assistant", Sequence: uint64(2*i + 2), Parts: parts},
					protocol.ConversationEntry{Turn: run.Turn, ID: "result_" + id, Author: "tool", Sequence: uint64(2*i + 3), Parts: []protocol.ConversationPart{result}},
				)
			}
			s.Drafts = []protocol.ConversationDraft{{Turn: run.Turn, ID: "draft", Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Done"}}}}
			state := client.ConversationState{Connected: true, Snapshot: s}
			var turns []conversation.Turn
			b.ReportAllocs()
			for b.Loop() {
				turns, _, _, _, _ = projectTranscript(state, "en")
			}
			if len(turns) != 1 || len(turns[0].Reply.Blocks) != n+(n+3)/4+1 || turns[0].Reply.Blocks[len(turns[0].Reply.Blocks)-1].Text != "Done" {
				b.Fatal("unexpected projection")
			}
		})
	}
}

// A single withdrawal in an otherwise long history should not require a
// full page copy on every draft update.
func BenchmarkTranscriptSkippedTool(b *testing.B) {
	s := fragmentedSnapshot(protocol.NodeID{1}, protocol.SessionID{2}, 1024, 32)
	turn := s.Page.Runs[0].Turn
	s.Page.Entries = append(s.Page.Entries,
		protocol.ConversationEntry{Turn: turn, ID: "batch", Sequence: 1026, Author: "assistant", Parts: []protocol.ConversationPart{transcriptTool("withdrawn", "read_file")}},
		protocol.ConversationEntry{Turn: turn, ID: "skip", Sequence: 1027, Author: "tool", Parts: []protocol.ConversationPart{{Kind: "resource", Data: json.RawMessage(`{"type":"tool_skipped","id":"withdrawn","name":"read_file"}`)}}},
	)
	state := client.ConversationState{Connected: true, Snapshot: s}
	b.ReportAllocs()
	for b.Loop() {
		turns, _, _, _, _ := projectTranscript(state, "en")
		if len(turns) != 1 || len(turns[0].Reply.Blocks) != 1 || turns[0].Reply.Blocks[0].Kind != conversation.TextBlock {
			b.Fatal("withdrawn call must not appear")
		}
	}
}

// A single compaction marker used to displace the draft at the end of a
// long tool turn, copying the entire block array on every streamed delta.
func compactedToolHistory() client.ConversationState {
	s := fragmentedSnapshot(protocol.NodeID{1}, protocol.SessionID{2}, 0, 0)
	run := &s.Page.Runs[0]
	run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
	for i := range 128 {
		id := fmt.Sprintf("read_%d", i)
		s.Page.Entries = append(s.Page.Entries,
			protocol.ConversationEntry{Turn: run.Turn, ID: id, Sequence: uint64(len(s.Page.Entries) + 1), Author: "assistant", Parts: []protocol.ConversationPart{transcriptTool(id, "read_file")}},
			protocol.ConversationEntry{Turn: run.Turn, ID: "result_" + id, Sequence: uint64(len(s.Page.Entries) + 2), Author: "tool", Parts: []protocol.ConversationPart{transcriptResult(id, "read_file")}})
		if i == 63 {
			s.Page.Entries = append(s.Page.Entries, protocol.ConversationEntry{Turn: run.Turn, ID: "summary", Sequence: uint64(len(s.Page.Entries) + 1), Author: "system", Parts: []protocol.ConversationPart{{Kind: "compaction", Data: "Summary"}}})
		}
	}
	s.Drafts = []protocol.ConversationDraft{{Turn: run.Turn, ID: "draft", Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Next"}}}}
	return client.ConversationState{Connected: true, Snapshot: s}
}

func TestCompactedToolHistoryCapacity(t *testing.T) {
	turns, _, _, _, _ := projectTranscript(compactedToolHistory(), "en")
	blocks := turns[0].Reply.Blocks
	if len(blocks) != 130 || blocks[64].Kind != conversation.CompactionBlock || blocks[129].Text != "Next" || cap(blocks) != len(blocks) {
		t.Fatalf("unexpected compacted reply length %d, capacity %d", len(blocks), cap(blocks))
	}
}

func BenchmarkCompactedToolHistory(b *testing.B) {
	state := compactedToolHistory()
	b.ReportAllocs()
	for b.Loop() {
		projectTranscript(state, "en")
	}
}
