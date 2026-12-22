package conversation

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestPublishedHistoryRetainsLongGuidanceDuringSiblingStream(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{}
	a.generation, a.revision = 1, 1
	old := Turn{ID: "previous", Reply: Reply{Status: Completed}}
	for i := range maxProjectedItems + 1 {
		input := Input{ID: fmt.Sprintf("guide-%d", i), User: fmt.Sprintf("Instruction %d", i)}
		old.Segments = append(old.Segments, Segment{From: i, Inputs: []Input{input}})
		old.Reply.Blocks = append(old.Reply.Blocks, Block{Text: "Acknowledged"})
	}
	turns := []Turn{old, {ID: "current", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Writing"}}}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 960, 1300, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	last := &old.Segments[len(old.Segments)-1].Inputs[0]
	if !tt.HasText(last.User) {
		t.Fatal("missing final instruction")
	}
	publish := func() {
		a.generation++
		s.UpdateSession("chat", turns, session, a)
	}
	for range 9 {
		turns[1].Reply.Blocks[0].Text += " more"
		checkRowRefresh(t, tt, false, publish)
	}
	if !tt.HasText(turns[1].Reply.Blocks[0].Text) {
		t.Fatal("stream stopped advancing")
	}
	last.User = "Revised instruction"
	checkRowRefresh(t, tt, true, publish)
	if !tt.HasText(last.User) {
		t.Fatal("missed in-place correction in the last segment")
	}
	checkRowRefresh(t, tt, false, publish)
	a.revision++
	checkRowRefresh(t, tt, true, publish)

	// Mutable feeds keep their original snapshot bounds.
	m := s.lists["chat"].mount
	a.revision = 0
	if p := m.publishedSnapshot(0, 1, nil); p == nil || p.history || len(p.guidance) != 0 {
		t.Fatal("retained history without a resource revision")
	}
	a.revision = 1
	turns[0].Reply.Blocks[0] = Block{Kind: ToolsBlock, Calls: []Call{{Output: &Output{AttachCards: func() {}}}}}
	if p := m.publishedSnapshot(0, 2, nil); p == nil || p.history || len(p.guidance) != 0 {
		t.Fatal("copied unbounded guidance for an unsupported output")
	}
	if new(guidanceSnapshot).capture(m, &old) {
		t.Fatal("unbounded snapshot outside published history")
	}
}

func TestPublishedActiveTurnRetainsLongGuidance(t *testing.T) {
	s, session, a := New(), &Session{}, &movingFeed{}
	a.generation, a.revision = 1, 1
	turns := []Turn{{ID: "live", Reply: Reply{Status: Running, Phase: Generating}}}
	row := &turns[0]
	for i := range maxProjectedItems + 1 {
		input := Input{ID: fmt.Sprintf("guide-%d", i), User: fmt.Sprintf("Instruction %d", i)}
		row.Segments = append(row.Segments, Segment{From: i, Inputs: []Input{input}})
		row.Reply.Blocks = append(row.Reply.Blocks, Block{Text: "Acknowledged"})
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 960, 1300, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	publish := func() {
		a.generation++
		s.UpdateSession("chat", turns, session, a)
	}
	tail := &row.Reply.Blocks[len(row.Reply.Blocks)-1]
	for i := range 4 {
		tail.Text = fmt.Sprintf("Streaming %d", i)
		checkRowRefresh(t, tt, false, publish)
		if !tt.HasText(tail.Text) {
			t.Fatal("latest answer did not advance")
		}
	}
	last := &row.Segments[len(row.Segments)-1].Inputs[0]
	last.User = "Corrected instruction"
	checkRowRefresh(t, tt, true, publish)
	if !tt.HasText(last.User) {
		t.Fatal("missed correction to the last input")
	}
	checkRowRefresh(t, tt, false, publish)
	a.revision = 0
	if p := s.lists["chat"].mount.publishedSnapshot(0, 2, nil); p == nil || p.bound || len(p.guidance) != 0 {
		t.Fatal("retained unversioned long guidance")
	}
}
