package conversation

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOpeningHistoryRetainsPlainRowsWithoutFeedVersions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		connection Connection
		feed       Actions
	}{
		{"opening", Connected, &movingFeed{}},
		{"offline", Offline, &movingFeed{}},
		{"unversioned", Connected, still{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, session := New(), &Session{Connection: tc.connection}
			turns := []Turn{reviewTurn()}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, tc.feed)
			}, 1080, 800, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			update := func() { s.UpdateSession("chat", turns, session, tc.feed) }
			for range 6 {
				turns[0].Reply.Blocks = slices.Clone(turns[0].Reply.Blocks)
				checkRowRefresh(t, tt, false, update)
				checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
			}
			turns[0].Reply.Blocks[1].Text = "Changed report"
			checkRowRefresh(t, tt, true, update)
			if !tt.HasText("Changed report") || tt.HasText("Initial report") {
				t.Fatalf("stale provisional text: %q", tt.Texts())
			}
			turns[0].Reply.Blocks[1].Text = "[report](report.html)"
			checkRowRefresh(t, tt, true, update)
			checkRowRefresh(t, tt, true, update)
			if a, ok := tc.feed.(*movingFeed); ok {
				a.generation, a.revision = 1, 1
				checkRowRefresh(t, tt, true, update)
				checkRowRefresh(t, tt, false, update)
			}
		})
	}
}

func TestPendingInputBeforeFirstFeedPublication(t *testing.T) {
	s, session, feed := New(), &Session{}, &movingFeed{}
	turns := []Turn{{ID: "pending", User: "Send this", InputOnly: true, Arriving: true, Delivery: Sending}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 960, 600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	for range 6 {
		checkRowRefresh(t, tt, false, update)
		checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	}
	turns[0].User = "Changed draft"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Changed draft") {
		t.Fatal("draft change missing")
	}
	turns[0].InputOnly, turns[0].Arriving, turns[0].Delivery = false, false, NoDelivery
	turns[0].Reply = Reply{Status: Completed, Blocks: []Block{{Text: "Admitted"}}}
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Admitted") {
		t.Fatal("reply missing after admission")
	}
}
