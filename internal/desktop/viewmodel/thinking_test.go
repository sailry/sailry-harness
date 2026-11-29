package viewmodel

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

// The composer's beam shows from sending until the answer starts: a
// running reply thinks while it has shown only reasoning or retries.
func TestConversationThinkingEndsWhenTheAnswerStarts(t *testing.T) {
	turn := conversation.Turn{Reply: conversation.Reply{Status: conversation.Running}}
	cv := &Conversation{Turns: []conversation.Turn{turn}}
	if !cv.Thinking() {
		t.Fatal("a reply with nothing yet is not thinking")
	}
	cv.Turns[0].Reply.Blocks = []conversation.Block{{Kind: conversation.ReasoningBlock}}
	if !cv.Thinking() {
		t.Fatal("reasoning ended the thinking")
	}
	cv.Turns[0].Reply.Blocks = append(cv.Turns[0].Reply.Blocks, conversation.Block{Kind: conversation.TextBlock})
	if cv.Thinking() {
		t.Fatal("the answer did not end the thinking")
	}
	cv.Turns[0].Reply = conversation.Reply{}
	if cv.Thinking() {
		t.Fatal("a finished reply is thinking")
	}
}
