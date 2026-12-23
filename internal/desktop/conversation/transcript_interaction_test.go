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

// Replay UI actions between publications. Assert the lifetime of the
// changed row as well as its siblings, even below the inspector budget.
func TestLongTranscriptInteractionReplay(t *testing.T) {
	s, sess := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := transcriptHistory(1000)
	for i := 1; i < len(turns); i += 2 {
		turns[i].InputOnly = true
		turns[i].Reply = Reply{}
	}
	history := reviewTurn()
	history.User = strings.Repeat("Review a long input\n", 9)
	history.Reply.Blocks[2].Text += strings.Repeat("\n| stable | data | last |", 12)
	turns = append(turns, history, Turn{ID: "tail", User: "Next question", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{
		{Kind: ToolsBlock, Calls: []Call{{ID: "checking", Label: "Checking", Running: true, Standalone: true}}},
		{Text: "Streaming"},
	}}})
	tail := &turns[len(turns)-1].Reply
	active := ui.NewSignal("chat")
	other := []Turn{{ID: "other", User: "Other session", InputOnly: true}}
	reading := ui.NewSignal("")
	s.ReaderActive = func(id string) bool { return reading.Get() == id }
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(active.Get, func(id string) {
			if id == "chat" {
				View(c, s, id, turns, sess, a)
			} else {
				View(c, s, id, other, &Session{}, a)
			}
		})
	}, 1100, 1900, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	step := func(name string, update func()) {
		t.Helper()
		start := len(tt.Remakes())
		update()
		tt.Advance(50 * time.Millisecond)
		for _, r := range tt.Remakes()[start:] {
			if r.Remade() && strings.Contains(r.At, "transcript_list.go:") {
				t.Errorf("%s remounted transcript rows: %+v", name, r)
			}
		}
	}
	click := func(key string) {
		t.Helper()
		if err := tt.Click(i18n.In("en", key)); err != nil {
			t.Fatal(key, err)
		}
	}
	for round := range 6 {
		step("stream and progress", func() {
			a.generation++
			tail.Elapsed += time.Second
			tail.Blocks[1].Text += "!"
			tail.Blocks[0].Calls[0].Detail = tail.Blocks[1].Text
			s.UpdateSession("chat", turns, sess, a)
		})
		step("open work", func() { clickRow(t, tt, i18n.In("en", StatusKey(Completed))) })
		if !tt.HasText("Inspect sources") {
			t.Fatal("work did not open")
		}
		step("hover tool", func() {
			if el, ok := tt.Find("Inspect sources"); ok {
				tt.MoveTo(el.Center())
			} else {
				t.Fatal("missing tool")
			}
		})
		step("collapse work", func() { clickRow(t, tt, i18n.In("en", StatusKey(Completed))) })
		step("expand input", func() { click("message_expand") })
		step("publish while expanded", func() { s.NotifySession("chat") })
		step("collapse input", func() { click("message_collapse") })
		step("start reading", func() { reading.Set("review") })
		if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "reader_stop")); !ok {
			t.Fatal("missing stop button")
		}
		step("stop reading", func() { reading.Set("") })
		step("deliver again", func() { s.NotifySession("chat") })
		if !tt.HasText("Passed") || !tt.HasText(tail.Blocks[1].Text) {
			t.Fatalf("lost content in cycle %d", round)
		}
		step("switch away", func() { active.Set("other") })
		if !tt.HasText("Other session") {
			t.Fatal("did not switch")
		}
		step("switch back", func() { active.Set("chat") })
	}
}

func TestPublishedInputTracksEditsAcrossNotifications(t *testing.T) {
	s, sess := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{{ID: "note", User: "Original input", InputOnly: true}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, sess, a)
	}, 900, 600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	start := len(tt.Remakes())
	for range 5 {
		a.generation++
		s.UpdateSession("chat", turns, sess, a)
		s.NotifySession("chat")
		tt.Frame()
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && strings.Contains(r.At, "transcript_list.go:") {
			t.Errorf("unchanged input rebuilt: %+v", r)
		}
	}
	if !tt.HasText("Original input") {
		t.Fatal("missing input")
	}
	turns[0].User = "Revised input"
	s.NotifySession("chat")
	tt.Frame()
	if !tt.HasText("Revised input") || tt.HasText("Original input") {
		t.Fatal("input did not follow edit")
	}
}
