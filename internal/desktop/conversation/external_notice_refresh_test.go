package conversation

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExternalNoticeRetainsPublishedInput(t *testing.T) {
	s, feed := New(), &publishedFeed{}
	feed.generation, feed.revision = 1, 1
	turns := []Turn{{ID: "notice", User: "From chat", InputOnly: true,
		ExternalSender: &protocol.ConversationExternalSender{Name: "Member", Channel: "Work chat"},
		Reply:          Reply{Notice: true, Status: Completed},
	}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, &Session{}, feed)
	}, 920, 640, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, &Session{}, feed) }
	for i := range 6 {
		if i >= 3 {
			feed.generation++
		}
		sender := *turns[0].ExternalSender
		turns[0].ExternalSender = &sender
		checkRowRefresh(t, tt, false, update)
	}
	checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	turns[0].ExternalSender.Name = "Colleague"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Colleague") || tt.HasText("Member") {
		t.Fatalf("stale sender: %q", tt.Texts())
	}
	turns[0].User = "Corrected"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Corrected") || tt.HasText("From chat") {
		t.Fatal("stale message")
	}
	feed.revision++
	checkRowRefresh(t, tt, true, update)
	turns[0].InputOnly = false
	turns[0].Reply.Blocks = []Block{{Text: "Now answered"}}
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Now answered") {
		t.Fatal("transition from input to reply was missed")
	}
}
