package conversation

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestActiveReplyKeepsMountedContent(t *testing.T) {
	s := New()
	a := &reviewFeed{feedActions: feedActions{generation: 1}}
	session := &Session{}
	turns := []Turn{{ID: "tail", User: "Input", Reply: Reply{Status: Running, Phase: Generating, Elapsed: time.Second, Blocks: []Block{{Text: "Already visible\n\nOpen"}}}}}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 840, 700, ui.TesterOptions{})
	defer tt.Close()
	tt.Frame()
	refresh := func(remade bool) {
		checkRowRefresh(t, tt, remade, func() { s.UpdateSession("chat", turns, session, a) })
	}
	refresh(false)
	for i := 2; i <= 4; i++ {
		turns[0].Reply.Elapsed = time.Duration(i) * time.Second
		refresh(false)
		if !tt.HasText(Elapsed(turns[0].Reply.Elapsed)) {
			t.Fatalf("stale elapsed: %q", tt.Texts())
		}
	}
	a.generation++
	turns[0].Reply.Elapsed += 75 * time.Millisecond
	turns[0].Reply.Blocks = []Block{{Text: "Already visible\n\nOpen updated"}}
	refresh(false)
	// The mounted Markdown view reveals just the appended suffix over time.
	tt.Advance(time.Second)
	if !tt.HasText("Open updated") {
		t.Fatalf("lost append: %q", tt.Texts())
	}
	// A real control change must rebuild the row, not replay its answer.
	turns[0].Controls.NoEdit = true
	refresh(true)
	if !tt.HasText("Open updated") {
		t.Fatalf("old text replayed: %q", tt.Texts())
	}
	turns[0].Reply.Blocks[0].Text = "Replacement"
	refresh(true)
	for range 5 {
		tt.Advance(25 * time.Millisecond)
	}
	if !tt.HasText("Replacement") || tt.HasText("Already visible") {
		t.Fatal("correction not applied")
	}
	turns[0].Reply.Phase = Thinking
	refresh(true)
	turns[0].Reply.Blocks = nil
	refresh(true)
	turns[0].Reply.Elapsed = 5 * time.Second
	refresh(false)
	if !tt.HasText("5s") {
		t.Fatalf("stale thinking clock: %q", tt.Texts())
	}
	turns[0].Reply.Phase = Compacting
	refresh(true)
	turns[0].Reply.PhaseElapsed = 7 * time.Second
	refresh(false)
	if !tt.HasText("7s") {
		t.Fatalf("stale phase clock: %q", tt.Texts())
	}
	turns[0].Reply.Status = Completed
	refresh(true)
}

func TestActiveReplyRevealFollowsTextBlock(t *testing.T) {
	s, session := New(), &Session{}
	a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 2}
	const prefix = "Checking the previous answer before making changes"
	turns := []Turn{{ID: "tail", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: prefix}}}}}
	tt := ui.NewTesterWith(func() { c := ui.Current(); theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 840, 800, ui.TesterOptions{})
	defer tt.Close()
	tt.Frame()
	r := &turns[0].Reply
	refresh := func() { a.generation++; s.UpdateSession("chat", turns, session, a); tt.Frame() }
	r.Phase = Thinking
	refresh()
	if !tt.HasText(prefix) {
		t.Fatal("static phase did not show full text")
	}
	r.Phase = Generating
	r.Blocks[0].Text += " and continuing"
	refresh()
	if !tt.HasText(prefix) {
		t.Errorf("resumed generation replayed visible text: %q", tt.Texts())
	}
	for range 16 {
		tt.Advance(25 * time.Millisecond)
	}
	first := r.Blocks[0].Text
	if !tt.HasText(first) {
		t.Fatal("missing first answer")
	}
	r.Blocks = append(r.Blocks, Block{Kind: ToolsBlock, Calls: []Call{{ID: "tool", Label: "Inspect"}}}, Block{Text: first + " after the tool"})
	refresh()
	if got := strings.Count(strings.Join(tt.Texts(), "\n"), first); got != 1 {
		t.Fatalf("new block inherited the previous reveal: %q", tt.Texts())
	}
	for range 16 {
		tt.Advance(25 * time.Millisecond)
	}
	if !tt.HasText(first + " after the tool") {
		t.Fatalf("new block never appeared: %q", tt.Texts())
	}
}

func TestActiveReplyRetainsToolPrefixAndUpdatesHistory(t *testing.T) {
	s := New()
	a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 2}
	session := &Session{}
	blocks := func(text string) []Block {
		return []Block{{Text: strings.Clone("Same")}, {Kind: ToolsBlock, Calls: []Call{{ID: "call", Label: strings.Clone("Inspect"), Detail: "file.go", Output: &Output{Text: "ok"}}}}, {Text: text}}
	}
	turns := []Turn{{ID: "older", User: "Original", Reply: Reply{Blocks: []Block{{Text: "Earlier"}}}}, {ID: "tail", User: "Input", Reply: Reply{Status: Running, Phase: Generating, Blocks: blocks("Same")}}}
	tt := ui.NewTesterWith(func() { c := ui.Current(); theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 840, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	turns[1].Reply.Blocks = blocks("Same answer")
	checkRowRefresh(t, tt, false, update)
	if !slices.Contains(tt.Texts(), "Same answer") || !slices.Contains(tt.Texts(), "Same") {
		t.Fatalf("wrong stream target: %q", tt.Texts())
	}
	checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	turns[0].User = "Corrected"
	turns[1].Reply.Blocks = blocks("Same answer continues")
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Corrected") || !tt.HasText("Same answer continues") {
		t.Fatalf("one of the updates was lost: %q", tt.Texts())
	}
	turns[1].Reply.Blocks[1].Calls[0].Detail = "changed.go"
	checkRowRefresh(t, tt, true, update)
	checkRowRefresh(t, tt, true, func() { s.setWork("chat", "work-tail", false) })
	if slices.Contains(tt.Texts(), "Same") || !slices.Contains(tt.Texts(), "Same answer continues") {
		t.Fatalf("work disclosure stale: %q", tt.Texts())
	}
}

type tickingFeed struct {
	resourceFeed
	start, phase time.Time
}

func (a *tickingFeed) TranscriptClock(int) (time.Time, time.Time) { return a.start, a.phase }

func TestReplyClockRunsWithoutSessionPublication(t *testing.T) {
	s, session := New(), &Session{}
	a := &tickingFeed{resourceFeed: resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{{ID: "running", User: "Input", Reply: Reply{Status: Running, Phase: Thinking, Elapsed: time.Second}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		a.start = c.Now().Add(-time.Second)
		View(c, s, "chat", turns, session, a)
	}, 870, 740)
	defer tt.Close()
	tt.Frame()
	before := len(tt.Remakes())
	for i := 2; i <= 7; i++ {
		tt.Advance(time.Second)
		if !tt.HasText(Elapsed(time.Duration(i) * time.Second)) {
			t.Fatalf("stopped at %d: %q", i, tt.Texts())
		}
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && r.Made > 0 {
			t.Fatalf("timer rebuilt UI: %+v", r)
		}
	}
	a.start = a.start.Add(-10 * time.Second)
	s.UpdateSession("chat", turns, session, a)
	tt.Frame()
	if !tt.HasText("17s") {
		t.Fatalf("clock did not rebase: %v", tt.Texts())
	}
	turns[0].Reply = Reply{Status: Completed, Elapsed: 20 * time.Second}
	a.generation++
	s.UpdateSession("chat", turns, session, a)
	tt.Advance(5 * time.Second)
	if !tt.HasText("20s") {
		t.Fatalf("completed clock advanced: %q", tt.Texts())
	}
}
