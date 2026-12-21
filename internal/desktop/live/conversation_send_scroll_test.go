package live

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOutgoingFollowsNewLastRow(t *testing.T) {
	for _, fromHistory := range []bool{false, true} {
		t.Run(map[bool]string{true: "reading", false: "following"}[fromHistory], func(t *testing.T) {
			id := protocol.SessionID{1}
			snapshot := protocol.DefaultConversationSnapshot()
			snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
			snapshot.Page = cacheTestPage(id, 1, "Earlier")
			for i := byte(2); i <= 24; i++ {
				page := cacheTestPage(id, i, "Previous input")
				snapshot.Page.Runs = append(snapshot.Page.Runs, page.Runs...)
				snapshot.Page.Entries = append(snapshot.Page.Entries, page.Entries...)
			}
			r, cv, _, _ := watchCallbackTranscript(t, snapshot)
			var x *conversationActions
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				x = &conversationActions{r: r, c: c, cv: cv, comp: r.App.Composer(cv.ID)}
				r.App.BindSession(cv.ID, func() {
					r.beginConversationFrame()
					defer r.finishConversationFrame()
					r.conversationSeen[id] = true
					state, _ := r.conversationState(id)
					r.projectWatchedConversation(c, cv, id, state)
					r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, x)
				})
				conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, x)
			}, 780, 500, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			tt.Frame()
			tt.Frame()
			list := r.App.Messages.List(cv.ID)
			if fromHistory {
				list.ScrollTo(3, style.Start)
				tt.Frame()
				tt.Frame()
			}
			if list.AtEnd() == fromHistory || len(cv.Turns) != 24 {
				first, last := list.Visible()
				t.Fatalf("incorrect initial position %d..%d of %d, loading %v", first, last, len(cv.Turns), cv.Session.Loading)
			}
			message := composer.Message{Text: strings.Repeat("New message\n", 15) + "Last line"}
			pending := x.stageOutgoing(message)
			tt.Frame()
			if _, end := list.Visible(); !list.AtEnd() || end != 24 || len(cv.Turns) != 25 {
				first, last := list.Visible()
				t.Fatalf("send left viewport at %d..%d of %d", first, last, len(cv.Turns))
			}
			tt.Frame()
			if !list.AtEnd() {
				t.Fatal("outgoing row did not stay at end")
			}
			list.ScrollTo(3, style.Start)
			tt.Frame()
			tt.Frame()
			first, _ := list.Visible()
			pending.turn = protocol.TurnID{99}
			r.App.NotifySession(cv.ID)
			tt.Advance(time.Second)
			if next, _ := list.Visible(); list.AtEnd() || next != first {
				t.Fatalf("receipt overrode manual scroll %d -> %d", first, next)
			}
		})
	}
}
