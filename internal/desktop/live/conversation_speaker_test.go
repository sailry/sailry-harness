package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConversationRendersCapturedSpeakersOnlyOnTheirReplies(t *testing.T) {
	turn := protocol.TurnID{1}
	callID := "more-work"
	page := protocol.DefaultConversationPage()
	page.Runs = []protocol.ConversationRun{{Turn: turn, Status: "running"}}
	page.Entries = []protocol.ConversationEntry{
		{ID: "question", Sequence: 1, Turn: turn, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Please review this"}}},
		{ID: "role", Sequence: 2, Turn: turn, Author: "system", Speaker: "Captured reviewer", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Role answer"}}},
		{ID: "call", Sequence: 3, Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{ID: &callID, Name: "read_file"}}}},
		{ID: "result", Sequence: 4, Turn: turn, Author: "tool", Parts: []protocol.ConversationPart{{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{ID: &callID, Name: "read_file", Summary: &protocol.ToolDetailSummary{}}}}},
		{ID: "lead", Sequence: 5, Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Ordinary lead reply"}}},
	}
	state := client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Page: page, Drafts: []protocol.ConversationDraft{
		{ID: "stream", Turn: turn, Author: "assistant", Speaker: "Captured team", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Streaming "}, {Kind: "text", Data: "answer"}}},
	}}}
	turns, _, _, _ := Conversation(state, "en")
	for _, block := range turns[0].Reply.Blocks {
		if block.Kind != conversation.TextBlock {
			continue
		}
		want := map[string]string{"Role answer": "Captured reviewer", "Ordinary lead reply": "", "Streaming answer": "Captured team"}
		if label, ok := want[block.Text]; !ok || label != block.Label {
			t.Fatalf("text block lost its independent speaker: %+v", block)
		}
	}
	view := conversation.New()
	tester := ui.NewTesterWith(func(c *ui.Context) {
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column(c).Fill().Children(func() { conversation.View(c, view, "session", turns, &conversation.Session{}, referenceViewActions{}) })
	}, 900, 1100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tester.SetLocale("en")
	tester.Frame()
	tester.Frame()
	var bottom float32
	for _, content := range []string{"Captured reviewer", "Role answer", "Ordinary lead reply", "Captured team", "Streaming answer"} {
		bounds, ok := tester.Find(content)
		if !ok || bounds.Y < bottom {
			t.Fatalf("%q was missing or out of order in the collapsed transcript: %q", content, tester.Texts())
		}
		bottom = bounds.Y + bounds.H
	}
}
