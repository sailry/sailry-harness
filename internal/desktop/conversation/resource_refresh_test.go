package conversation

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWindowPanelResourceRevisionsRetainRunningTurn(t *testing.T) {
	const id, slot = "bot", "sidebar/bot"
	s, feed := New(), &dockedBotPreview{}
	feed.generation, feed.revision, feed.scope = 1, 1, slot
	session := &Session{DefaultSpeaker: "Assistant", HideTurnMenus: true, HideTurnChanges: true}
	table := "| A | B | C |\n|---|---|---|\n" + strings.Repeat("| One | Two | Three |\n", 22)
	turns := []Turn{{ID: "active", User: "Inspect this", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: []Block{
		{Text: table},
		{Kind: ToolsBlock, Calls: []Call{{ID: "check", Label: "Inspect files", Output: &Output{}}}},
	}}}}
	apply := func(n int) {
		turns[0].Reply.Blocks[1].Calls[0].Load = func(show func(*Output)) func() {
			show(&Output{Text: fmt.Sprintf("Detail %d", n)})
			return nil
		}
	}
	apply(0)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		DockedSlot(c, s, slot, id, turns, session, feed, nil)
	}, 1050, 1800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Three") {
		t.Fatal("missing table")
	}
	start := len(tt.Remakes())
	update := func() { s.UpdateSlot(slot, id, turns, session, feed) }
	for i := 1; i <= 6; i++ {
		feed.generation++
		feed.revision++
		apply(i)
		update()
		tt.Frame()
	}
	if err := tt.Click("Inspect files"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Detail 6") {
		t.Fatalf("stale callback: %q", tt.Texts())
	}
	checkResourceRefresh(t, tt, start)
	feed.scope = "another"
	checkRowRefresh(t, tt, true, update)
}

func TestPublishedResourceRevisionsRetainReplyTable(t *testing.T) {
	s, feed := New(), &movingFeed{}
	feed.generation, feed.revision = 1, 1
	table := "| A | B | C |\n|---|---|---|\n" + strings.Repeat("| One | Two | Three |\n", 22)
	turns := []Turn{
		{ID: "report", User: "Inspect this", Reply: Reply{Status: Completed, Blocks: []Block{{Text: table + "\n[Report](report.html)"}}}},
		{ID: "active", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Working"}}}},
	}
	session := func(n int) *Session {
		return &Session{Embed: func(_, _, dest, _ string, _ bool) (Embed, bool) {
			return Embed{File: &File{ID: dest, Path: fmt.Sprintf("Report-%d.html", n)}}, true
		}}
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session(0), feed)
	}, 1050, 1800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Three") || !tt.HasText("Report-0.html") {
		t.Fatal("missing table or file")
	}
	start := len(tt.Remakes())
	for i := 1; i <= 6; i++ {
		feed.generation++
		feed.revision++
		turns[1].Reply.Blocks[0].Text += "!"
		s.UpdateSession("chat", turns, session(i), feed)
		tt.Frame()
		if !tt.HasText(fmt.Sprintf("Report-%d.html", i)) || tt.HasText(fmt.Sprintf("Report-%d.html", i-1)) || !tt.HasText("Three") {
			t.Fatal("stale embed or missing table")
		}
	}
	checkResourceRefresh(t, tt, start)
	feed.revision++
	checkRowRefresh(t, tt, true, func() { s.UpdateSession("chat", turns, &Session{}, feed) })
	if tt.HasText("Report-6.html") {
		t.Fatal("file survived removal of the resolver")
	}
}

func checkResourceRefresh(t *testing.T, tt *ui.Tester, start int) {
	t.Helper()
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && (r.Made > 100 || strings.Contains(r.At, "transcript_list.go:")) {
			t.Errorf("resource invalidation remounted unrelated content: %+v", r)
		}
	}
}
