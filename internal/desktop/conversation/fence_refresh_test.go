package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A custom fence makes the completed row use the full published snapshot.
// A sibling's delta must not send the same text back through the parser.
func TestPublishedHistorySkipsRepeatedClassification(t *testing.T) {
	a := &publishedFeed{}
	a.generation, a.revision = 1, 1
	s, session := New(), &Session{}
	body := strings.Repeat("Plain paragraph.\n\n", 64) + "```card\n{}\n```\n\nVisible end"
	turns := []Turn{
		{ID: "history", Reply: Reply{Status: Completed, Blocks: []Block{{Text: body}}}},
		{ID: "tail", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Streaming"}}}},
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 960, 740, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Visible end") {
		t.Fatal("history is not mounted")
	}
	update := func() {
		a.generation++
		turns[1].Reply.Blocks[0].Text += " step"
		s.UpdateSession("chat", turns, session, a)
	}
	var row rowSnapshot
	m := s.lists["chat"].mount
	original := row.position(m, "history", 0, 1)
	if row.published == nil || !row.published.history {
		t.Fatal("missing full history snapshot")
	}
	n := uint64(1)
	compare := testing.AllocsPerRun(50, func() {
		n++
		a.generation++
		if m.publishedSnapshot(0, n, row.published) != row.published {
			t.Fatal("history snapshot changed")
		}
	})
	if allocs := testing.AllocsPerRun(50, func() {
		n++
		a.generation++
		if row.position(m, "history", 0, n) != original {
			t.Fatal("new history snapshot")
		}
	}); allocs > compare {
		t.Fatalf("refresh: %v allocations, snapshot comparison: %v", allocs, compare)
	}
	for range 9 {
		checkRowRefresh(t, tt, false, update)
	}
	turns[0].Reply.Blocks[0].Text = "Updated end"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Updated end") || tt.HasText("Visible end") {
		t.Fatal("stale history after earlier edit")
	}
}
