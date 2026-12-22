package conversation

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type pagingFeed struct{ publishedFeed }

func (*pagingFeed) LoadOlder() {}

func TestHistoryPrependKeepsCompletedControls(t *testing.T) {
	s, session := New(), &Session{Older: 2}
	a := &pagingFeed{}
	a.generation, a.revision = 1, 1
	turns := []Turn{{ID: "first", User: "First", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "First answer"}}}}, reviewTurn()}
	s.setWork("chat", "work-review", true)
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 2100, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	session.LoadingOlder = true
	checkRowRefresh(t, tt, false, update)
	session.LoadingOlder, session.OlderFailed = false, true
	checkRowRefresh(t, tt, false, update)
	failed := i18n.In("en", "chat_history_failed")
	if !tt.HasText(failed) {
		t.Fatal("missing retry marker")
	}
	session.OlderFailed = false
	session.Older--
	turns = append([]Turn{{ID: "older", User: "Earlier", Reply: Reply{Status: Completed}}}, turns...)
	checkRowRefresh(t, tt, false, update)
	if tt.HasText(failed) || !tt.HasText("Earlier") || !tt.HasText("First answer") || !tt.HasText("Initial report") {
		t.Fatalf("stale history: %q", tt.Texts())
	}
	turns[1].Reply.Blocks[0].Text = "Corrected"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Corrected") {
		t.Fatalf("stale after prepend: %q", tt.Texts())
	}
}
