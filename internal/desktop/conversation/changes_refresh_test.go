package conversation

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestReviewKeepsExpandedFileButtons(t *testing.T) {
	s, session := New(), &Session{}
	a := &reviewFeed{feedActions: feedActions{generation: 1}}
	turns := []Turn{reviewTurn()}
	turn := &turns[0]
	turn.Reply.Changes = nil
	s.setOpen("chat", "changes-more-review", true)
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 950, 12500, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	ch := &Changes{Undone: map[string]bool{}}
	for i := range maxProjectedItems + 2 {
		ch.Files = append(ch.Files, ChangedFile{Path: fmt.Sprintf("file-%03d.go", i), Added: 1})
	}
	update := func() { s.UpdateSession("chat", turns, session, a) }
	turn.Reply.Changes = ch
	checkRowRefresh(t, tt, false, update)
	const path = "file-002.go"
	rows := rowButtons(tt, path)
	if len(rows) == 0 || len(rowButtons(tt, "file-257.go")) == 0 {
		t.Fatal("missing expanded changes")
	}
	point := rows[0].Bounds.Center()
	tt.Press(point, 0)
	start := len(tt.Remakes())
	ch.Files[2].Added = 33
	ch.Undone[path] = true
	checkRowRefresh(t, tt, false, update)
	tt.Release(point)
	tt.Frame()
	if a.review != [2]string{"review", path} {
		t.Fatalf("lost review press: %v", a.review)
	}
	if !tt.HasText("+290") {
		t.Fatal("stale change totals")
	}
	ch.Files = slices.Insert(ch.Files, 0, ChangedFile{Path: "before.go"})
	checkRowRefresh(t, tt, false, update)
	for _, rec := range tt.Remakes()[start:] {
		if rec.Made > 32 || rec.Retired > 32 {
			t.Fatalf("replaced unrelated files: %+v", rec)
		}
	}
	turn.Reply.Changes = nil
	checkRowRefresh(t, tt, false, update)
	if len(rowButtons(tt, path)) > 0 {
		t.Fatal("kept removed changes")
	}
}
