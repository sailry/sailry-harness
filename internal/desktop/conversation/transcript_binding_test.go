package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestTranscriptRowIgnoresUnrelatedPreferences(t *testing.T) {
	s, session := New(), &Session{}
	feed := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{reviewTurn(), {ID: "active", User: "Next", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Answer"}}}}}
	var c *ui.Context
	tt := uitest.Fast(func(ctx *ui.Context) {
		c = ctx
		theme.Apply(c, "", theme.Light)
		kit.SetPreferences(c, kit.Preferences{MessageTextSize: 14})
		View(c, s, "chat", turns, session, feed)
	}, 1080, 1400, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	start := len(tt.Remakes())
	for i := range 6 {
		kit.SetPreferences(c, kit.Preferences{MessageTextSize: 14, ToastSeconds: uint64(10 + i)})
		turns[1].Reply.Blocks[0].Text += "!"
		feed.generation++
		s.UpdateSession("chat", turns, session, feed)
		tt.Frame()
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && strings.Contains(r.At, "transcript_list.go:") {
			t.Errorf("unrelated preference replaced a transcript row: %+v", r)
		}
	}
	if !tt.HasText("Passed") || !tt.HasText("Answer!!!!!!") {
		t.Fatalf("missing history or stream: %q", tt.Texts())
	}
	checkRowRefresh(t, tt, true, func() { kit.SetPreferences(c, kit.Preferences{MessageTextSize: 18}) })
}
