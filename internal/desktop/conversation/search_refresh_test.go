package conversation

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestPublishedSearchRetainsRowsDuringStream(t *testing.T) {
	s, session := New(), &Session{}
	s.setWork("chat", "work-review", true)
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{
		{ID: "old", User: strings.Repeat("Line\n", 8) + "needle", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Earlier answer"}}}},
		reviewTurn(),
		{ID: "live", User: "needle", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Working"}}}},
	}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1040, 1600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	s.OpenSearch("chat")
	tt.Frame()
	tt.Type("needle")
	tt.Frame()
	tt.Frame()
	fold := i18n.In("en", "message_expand")
	if !tt.HasText("1 of 2") || tt.HasText(fold) || !tt.HasText("Inspect sources") {
		t.Fatalf("current match should reveal the folded input: %q", tt.Texts())
	}
	update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	for _, suffix := range []string{" with", " nee", "dle", "!"} {
		turns[2].Reply.Blocks[0].Text += suffix
		checkRowRefresh(t, tt, false, update)
	}
	tt.Advance(time.Second)
	if !tt.HasText("Working with needle!") || tt.HasText(fold) {
		t.Fatalf("lost streamed answer or current match: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("2 of 2") || !tt.HasText(fold) {
		t.Fatalf("stepping the search did not refold the earlier match: %q", tt.Texts())
	}
	checkRowRefresh(t, tt, false, update)
	turns[1].Reply.Blocks[0].Calls[0].Label = "Changed operation"
	checkRowRefresh(t, tt, false, update)
	if !tt.HasText("Changed operation") {
		t.Fatal("search hid an actual tool change")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.SearchOpen() {
		t.Fatal("search did not close")
	}
	checkRowRefresh(t, tt, false, update)
}

func TestSearchRevisionRetainsVisibleHighlights(t *testing.T) {
	s, session := New(), &Session{}
	s.setWork("chat", "work-review", true)
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{
		{ID: "old", User: strings.Repeat("Line\n", 8) + "needle", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Earlier answer"}}}},
		reviewTurn(),
	}
	var deliver func(SearchPage)
	var reveal func(int, bool)
	var reads, reveals, canceled int
	s.Search = func(_, _ string, _ *uint64, done func(SearchPage)) func() {
		reads++
		deliver = done
		return func() { canceled++ }
	}
	s.Reveal = func(_ string, _ Match, done func(int, bool)) func() {
		reveals++
		reveal = done
		return func() {}
	}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1040, 1300, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	s.OpenSearch("chat")
	tt.Frame()
	tt.Type("need")
	tt.Frame()
	page := SearchPage{Matches: []Match{{Turn: -1, User: true, Target: "old"}}}
	deliver(page)
	tt.Frame()
	reveal(0, true)
	tt.Frame()
	tt.Frame()
	fold := i18n.In("en", "message_expand")
	if tt.HasText(fold) {
		t.Fatal("the revealed input remained folded")
	}
	for rev := uint64(1); rev <= 3; rev++ {
		checkRowRefresh(t, tt, false, func() { s.SyncSearch("chat", rev) })
		checkRowRefresh(t, tt, false, func() { deliver(page) })
		if tt.HasText(fold) || reveals != 1 {
			t.Fatal("lost or scrolled to the same match again across page revisions")
		}
	}
	// One request spans a burst of tool publications. A stale response
	// needs a single follow-up, and a current response needs none.
	s.SyncSearch("chat", 4)
	inflight := canceled
	for rev := uint64(5); rev <= 20; rev++ {
		s.SyncSearch("chat", rev)
	}
	if reads != 5 || canceled != inflight {
		t.Fatalf("revision burst restarted search: reads=%d canceled=%d", reads, canceled)
	}
	checkRowRefresh(t, tt, false, func() { deliver(page) })
	if reads != 6 {
		t.Fatalf("expected one catch-up request: reads=%d", reads)
	}
	s.SyncSearch("chat", 21)
	page.Matches[0].Revision = 21
	checkRowRefresh(t, tt, false, func() { deliver(page) })
	if reads != 6 || reveals != 1 {
		t.Fatalf("current result fetched or scrolled twice: reads=%d reveals=%d", reads, reveals)
	}
	s.SyncSearch("chat", 22)
	stale, prior := deliver, canceled
	before := len(tt.Remakes())
	tt.Type("le")
	tt.Frame()
	if canceled == prior || reads != 8 {
		t.Fatal("typing did not replace the old query")
	}
	stale(SearchPage{})
	deliver(page)
	tt.Frame()
	reveal(0, true)
	tt.Frame()
	for _, rec := range tt.Remakes()[before:] {
		if strings.Contains(rec.At, "transcript_list.go:") && rec.Remade() && rec.Made > 100 {
			t.Fatalf("typing remounted the unrelated review: %+v", rec)
		}
	}
	// A new entry in the same turn still requires authoritative reveal.
	beforeReveal := reveals
	s.SyncSearch("chat", 23)
	tt.Frame()
	page.Matches[0].Entry = "changed"
	deliver(page)
	tt.Frame()
	if reveals != beforeReveal+1 {
		t.Fatal("a different matching entry reused the previous reveal")
	}
	late := reveal
	s.SyncSearch("chat", 24)
	tt.Frame()
	deliver(SearchPage{})
	late(0, true)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(fold) {
		t.Fatal("empty search results kept a stale highlight")
	}
	s.SyncSearch("chat", 25)
	prior = canceled
	s.CloseSearchIn("chat")
	deliver(page)
	tt.Frame()
	if canceled == prior || s.SearchOpen() || !tt.HasText(fold) {
		t.Fatal("a closed search kept its request or restored stale marks")
	}
}

func TestSearchBindsRunningAnswer(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{{ID: "live", User: "Inspect", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{
		{Kind: ToolsBlock, Calls: []Call{{ID: "read", Label: "Read file"}}}, {Text: "A needle in the answer"},
	}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1040, 900, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Advance(time.Second)
	s.OpenSearch("chat")
	tt.Frame()
	for _, key := range []string{"nee", "d", "le"} {
		checkRowRefresh(t, tt, false, func() { tt.Type(key) })
	}
	tt.Advance(time.Second)
	if !tt.HasText("1 of 1") || !tt.HasText("A needle in the answer") || !tt.HasText("Read file") {
		t.Fatalf("lost tool or answer: %q", tt.Texts())
	}
	checkRowRefresh(t, tt, false, func() { s.CloseSearchIn("chat") })
}

func TestMarkFoldedQueryByteLength(t *testing.T) {
	if got := Mark("k", "K"); got != "<mark>k</mark>" {
		t.Fatalf("single-byte match = %q", got)
	}
	if got, want := Mark("K k", "K"), "<mark>K</mark> <mark>k</mark>"; got != want {
		t.Fatalf("folded search marks = %q, want %q", got, want)
	}
}

func TestSearchKeepsMatchingHistoryMounted(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{{ID: "history", User: "Find the needle", Reply: Reply{Status: Completed, Blocks: []Block{
		{Text: strings.Repeat("A long paragraph.\n\n", 80) + "The needle is here."},
	}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1080, 1350, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Advance(time.Second)
	checkRowRefresh(t, tt, false, func() { s.OpenSearch("chat") })
	for _, part := range []string{"nee", "d", "l", "e"} {
		checkRowRefresh(t, tt, false, func() { tt.Type(part) })
	}
	if !tt.HasText("1 of 2") {
		t.Fatalf("missing input or answer match: %q", tt.Texts())
	}
	checkRowRefresh(t, tt, false, func() { tt.Key(0, ui.KeyEnter) })
	if !tt.HasText("2 of 2") {
		t.Fatal("did not move from the input to the answer")
	}
	checkRowRefresh(t, tt, false, func() { tt.Key(0, ui.KeyEscape) })
}

func TestSearchPreservesReferenceWhileMarkingInput(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	clicked := 0
	session.References = map[string][]Reference{"card": {{ID: "file", Label: "Research", TypeKey: "directory_file_kind", Open: func() { clicked++ }}}}
	turns := []Turn{{ID: "card", User: "Open @Research", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Here"}}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 950, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Advance(time.Second)
	s.OpenSearch("chat")
	tt.Frame()
	checkRowRefresh(t, tt, false, func() { tt.Type("research") })
	if !tt.HasText("1 of 1") {
		t.Fatal("did not find reference text")
	}
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleLink {
			tt.ClickAt(item.Bounds.Center())
			break
		}
	}
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("reference opened %d times", clicked)
	}
}

func TestSearchDoesNotPublishSessionOrDiscardStreamingCell(t *testing.T) {
	s, session := New(), &Session{}
	a := &feedActions{generation: 1}
	turns := []Turn{{ID: "live", User: "needle", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Beginning"}}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 960, 800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	m := s.navigated
	before := m.revision.Peek()
	checkRowRefresh(t, tt, false, func() { s.OpenSearch("chat") })
	checkRowRefresh(t, tt, false, func() { tt.Type("nee") })
	if m.revision.Peek() != before || !tt.HasText("1 of 1") {
		t.Fatal("search should update its own state without notifying the session")
	}
	checkRowRefresh(t, tt, false, func() {
		turns[0].Reply.Blocks[0].Text += " of a needle"
		a.generation++
		s.UpdateSession("chat", turns, session, a)
	})
	tt.Advance(time.Second)
	if !tt.HasText("Beginning of a needle") {
		t.Fatal("lost the append while marking a match")
	}
	checkRowRefresh(t, tt, false, func() { s.CloseSearchIn("chat") })
}
