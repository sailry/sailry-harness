package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExternalSenderQueueToTranscript(t *testing.T) {
	const summary = "请处理 @Checkout 的任务 #T-20"
	session, turn := protocol.NewSessionID(), protocol.NewTurnID()
	origin := &protocol.TurnOrigin{Module: "mod/assistant", Label: "Inbox", Locales: map[string]string{"zh-CN": "收件箱"}}
	sender := &protocol.ConversationExternalSender{Name: "Inbox", ExternalID: "system:inbox:fixture"}
	message := protocol.ConversationInput{Text: summary, Context: "Internal instructions: " + protocol.NewProjectID().String(), ExternalSender: sender}
	state := client.ConversationState{Connected: true, Snapshot: protocol.DefaultConversationSnapshot()}
	page := &state.Snapshot.Page
	page.Session, page.Revision = session, 1
	page.Runs = []protocol.ConversationRun{{Session: session, Turn: turn, Sequence: 1, Kind: "task", Status: "queued", TurnOrigin: origin, Input: &protocol.ConversationSentInput{Message: message}}}
	page.Queue.Items = []protocol.ConversationPending{{Turn: turn, Kind: "task", Ready: true, Preview: message.Text}}
	turns, _, _, queue := Conversation(state, "zh-CN")
	if len(turns) != 0 || len(queue) != 1 || queue[0].Summary != summary || queue[0].Text != "" || queue[0].Marker == nil || queue[0].Marker.Locales["zh-CN"] != "收件箱" {
		t.Fatalf("queued external message: %+v, %+v", turns, queue)
	}
	page.Runs[0].Status = "running"
	for _, canonical := range []bool{false, true} {
		if canonical {
			page.Runs[0].Input = nil
			page.Entries = []protocol.ConversationEntry{{ID: "u", Turn: turn, Author: "user", Sequence: 1, TurnOrigin: origin, ExternalSender: sender, Parts: []protocol.ConversationPart{{Kind: "text", Data: summary}}}}
		}
		turns, _, _, queue = Conversation(state, "zh-CN")
		if len(queue) != 0 || len(turns) != 1 || turns[0].User != summary || turns[0].Marker != nil || turns[0].ExternalSender != sender || turns[0].Origin == nil || turns[0].Origin.Locales["zh-CN"] != "收件箱" || turns[0].Origin.Detail != "" {
			t.Fatalf("canonical=%v: %+v, %+v", canonical, turns, queue)
		}
	}
}

func TestExternalSenderHistoryProjection(t *testing.T) {
	for _, notice := range []bool{false, true} {
		session, turn := protocol.NewSessionID(), protocol.NewTurnID()
		sender := &protocol.ConversationExternalSender{Name: "Member", Channel: "Work chat"}
		state := client.ConversationState{Connected: true, Snapshot: protocol.DefaultConversationSnapshot()}
		page := &state.Snapshot.Page
		page.Session, page.Revision = session, 1
		run := protocol.ConversationRun{Session: session, Turn: turn, Sequence: 1, Kind: "task", Status: "completed", Notice: notice}
		if !notice {
			run.TurnOrigin = &protocol.TurnOrigin{Module: "mod/assistant", Label: "External channel"}
		}
		page.Runs = []protocol.ConversationRun{run}
		page.Entries = []protocol.ConversationEntry{{ID: "u", Turn: turn, Author: "user", Sequence: 1, ExternalSender: sender, Parts: []protocol.ConversationPart{{Kind: "text", Data: "From chat"}}}}
		turns, _, _, _, _ := projectTranscript(state, "en")
		if len(turns) != 1 || turns[0].ExternalSender != sender || turns[0].Marker != nil || turns[0].InputOnly != notice || turns[0].User != "From chat" {
			t.Fatalf("notice %v history: %+v", notice, turns)
		}
	}
}
