package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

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
