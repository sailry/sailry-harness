package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMountedResultBlocksStayWithCompletedTurn(t *testing.T) {
	m := &windowDockedConversation{session: protocol.SessionID{1}}
	history := view.ConversationToolHistory{Session: &m.session, Calls: []view.ConversationToolCall{
		{Turn: "later", Key: "pending"}, {Turn: "first", Key: "completed", Sequence: new("2")},
	}}
	opened := false
	m.projectResults(history, func(call view.ConversationToolCall) *view.ActionCard {
		if call.Key != "completed" {
			t.Fatal("pending result presented")
		}
		return &view.ActionCard{Title: "Storyboard", Detail: "Two scenes", Chips: view.ChipStrip{"16:9", "Ready"}, Media: view.MediaGrid{{Title: "Cover", Open: func() { opened = true }}}}
	})
	turn := "first"
	window := ui.NewTester(func(c *ui.Context) { m.renderResults(c, turn) }, 400, 500)
	window.Frame()
	for _, label := range []string{"Storyboard", "Two scenes", "16:9", "Ready", "Cover"} {
		if !window.HasText(label) {
			t.Fatalf("missing %q in result", label)
		}
	}
	click(t, window, ui.RoleButton, "Cover")
	if !opened {
		t.Fatal("media action not delivered")
	}
	turn = "later"
	window.Frame()
	if window.HasText("Storyboard") {
		t.Fatal("result crossed a turn")
	}
	turn = "first"
	m.session = protocol.SessionID{2}
	window.Frame()
	if window.HasText("Storyboard") {
		t.Fatal("result crossed a session")
	}
}
