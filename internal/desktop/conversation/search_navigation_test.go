package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSearchTracksRevealedInputThroughPrepend(t *testing.T) {
	for _, target := range []string{"owner", "joined"} {
		t.Run(target, func(t *testing.T) {
			s, session := New(), &Session{}
			a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
			input := strings.Repeat("Line\n", 8) + "needle"
			turn := Turn{ID: "owner", User: input, Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Answer"}}}}
			occurrence := 0
			if target == "joined" {
				// The earlier input also matches. Only the joined one should expand.
				turn.Segments = []Segment{{Inputs: []Input{{ID: "owner", User: "First needle"}, {ID: target, User: input}}}}
				occurrence = 1
			}
			turns := []Turn{turn}
			var deliver func(SearchPage)
			s.Search = func(_, _ string, _ *uint64, done func(SearchPage)) func() {
				deliver = done
				return func() {}
			}
			reveals := 0
			s.Reveal = func(_ string, _ Match, done func(int, bool)) func() {
				reveals++
				done(0, true)
				return func() {}
			}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1000, 1100, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			s.OpenSearch("chat")
			tt.Frame()
			tt.Type("needle")
			tt.Frame()
			page := SearchPage{Matches: []Match{{Turn: -1, Target: target, Entry: "e", User: true}}}
			deliver(page)
			tt.Frame()
			tt.Frame()
			expand := i18n.In("en", "message_expand")
			if tt.HasText(expand) || reveals != 1 {
				t.Fatalf("initial match was not revealed: %q", tt.Texts())
			}
			turns = append([]Turn{{ID: "older", User: "Other", Reply: Reply{Status: Completed}}}, turns...)
			a.generation++
			s.UpdateSession("chat", turns, session, a)
			tt.Frame()
			tt.Frame()
			if tt.HasText(expand) || s.highlight("chat", 0).current != -1 || s.highlight("chat", 1).current != occurrence {
				t.Fatalf("prepending history transferred the selected mark to another row: %q", tt.Texts())
			}
			s.SyncSearch("chat", 2)
			deliver(page)
			tt.Frame()
			if reveals != 1 || tt.HasText(expand) {
				t.Fatalf("re-reading the same match scrolled again: reveals=%d", reveals)
			}
		})
	}
}

func TestSearchKeepsSelectedEntryAfterRewind(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{{ID: "old", User: "needle"}, {ID: "selected", User: "needle"}, {ID: "new", User: "needle"}}
	var deliver func(SearchPage)
	s.Search = func(_, _ string, _ *uint64, done func(SearchPage)) func() {
		deliver = done
		return func() {}
	}
	var reveals []string
	s.Reveal = func(_ string, result Match, done func(int, bool)) func() {
		reveals = append(reveals, result.Entry)
		for i := range turns {
			if turns[i].ID == result.Target {
				done(i, true)
				return func() {}
			}
		}
		t.Fatal("attempted to reveal an unavailable turn")
		return nil
	}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1000, 1100, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	s.OpenSearch("chat")
	tt.Frame()
	tt.Type("needle")
	tt.Frame()
	page := SearchPage{Matches: []Match{
		{Turn: -1, User: true, Target: "new", Entry: "a"},
		{Turn: -1, User: true, Target: "selected", Entry: "b"},
		{Turn: -1, User: true, Target: "old", Entry: "c"},
	}}
	deliver(page)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("2 of 3") || strings.Join(reveals, "") != "ab" {
		t.Fatalf("initial selection did not advance: %v", reveals)
	}
	turns = turns[:2]
	a.generation++
	s.UpdateSession("chat", turns, session, a)
	s.SyncSearch("chat", 2)
	deliver(SearchPage{Matches: page.Matches[1:]})
	tt.Frame()
	tt.Frame()
	if !tt.HasText("1 of 2") || s.highlight("chat", 1).current != 0 || strings.Join(reveals, "") != "ab" {
		t.Fatalf("rewind moved or scrolled the selected match: %q %v", tt.Texts(), reveals)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("2 of 2") || strings.Join(reveals, "") != "abc" {
		t.Fatalf("navigation resumed at the old index: %q %v", tt.Texts(), reveals)
	}
}

func TestSearchRewindWithinLoadedPages(t *testing.T) {
	s := New()
	f := &search{open: true, shown: "needle", query: "needle", index: 3, selected: 3, matches: []Match{
		{Target: "a", Sequence: 9}, {Target: "b", Sequence: 8}, {Target: "c", Sequence: 7}, {Target: "d", Sequence: 6},
	}}
	s.finds = map[string]*search{"chat": f}
	var deliver func(SearchPage)
	var cursor *uint64
	reads := 0
	s.Search = func(_, _ string, before *uint64, done func(SearchPage)) func() {
		reads++
		cursor, deliver = before, done
		return func() {}
	}
	s.SyncSearch("chat", 2)
	deliver(SearchPage{Matches: []Match{{Target: "b", Sequence: 8}, {Target: "c", Sequence: 7}}, NextBefore: new(uint64(7))})
	if reads != 2 || cursor == nil || *cursor != 7 || f.index != 3 {
		t.Fatalf("jumped to a different match before restoring the next page: reads=%d index=%d", reads, f.index)
	}
	deliver(SearchPage{Matches: []Match{{Target: "d", Sequence: 6}, {Target: "e", Sequence: 5}}, NextBefore: new(uint64(5))})
	if result, ok := f.current(); !ok || result.Target != "d" || f.index != 2 || reads != 2 {
		t.Fatalf("lost the selected result across pages: %#v", f)
	}
}
