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

func TestWorkDisclosureDoesNotReplaceLargeTranscriptRow(t *testing.T) {
	for _, status := range []RunStatus{Running, Completed, Interrupted, Failed} {
		t.Run(StatusKey(status), func(t *testing.T) {
			s, session := New(), &Session{}
			feed := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
			turns := []Turn{reviewTurn()}
			r := &turns[0].Reply
			r.Status = status
			if status == Failed {
				r.Blocks = append(r.Blocks, Block{Kind: ErrorBlock, Text: "Upstream unavailable"})
			}
			r.Blocks[2].Text += strings.Repeat("\n| stable | data | last |", 16)
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, feed)
			}, 1080, 1750, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			if tt.HasText("Inspect sources") != (status != Completed) {
				t.Fatal("incorrect initial work visibility")
			}
			start := len(tt.Remakes())
			for i := range 6 {
				open := (i%2 == 0) == (status == Completed)
				s.setWork("chat", "work-review", open)
				tt.Frame()
				if !tt.HasText("Passed") || tt.HasText("Inspect sources") != open || status == Failed && !tt.HasText("Upstream unavailable") {
					t.Fatalf("stale disclosure at %d: %q", i, tt.Texts())
				}
				feed.generation++
				s.UpdateSession("chat", turns, session, feed)
				tt.Frame()
			}
			for _, rec := range tt.Remakes()[start:] {
				if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
					t.Errorf("work toggle rebuilt the message: %+v", rec)
				}
			}
			s.setWork("chat", "work-review", true)
			tt.Frame()
			checkRowRefresh(t, tt, false, func() {
				r.Blocks[0].Calls[0].Label = "Updated operation"
				feed.generation++
				s.UpdateSession("chat", turns, session, feed)
			})
			if !tt.HasText("Updated operation") || tt.HasText("Inspect sources") || !tt.HasText("Passed") {
				t.Fatal("expanded work ignored a new tool label")
			}
		})
	}
}

func TestGuidedPanelWorkDoesNotReplaceAnswerOnNextDelivery(t *testing.T) {
	for _, status := range []RunStatus{Running, Completed} {
		t.Run(StatusKey(status), func(t *testing.T) {
			s, session := New(), &Session{DefaultSpeaker: "Bot", HideTurnMenus: true, HideTurnChanges: true}
			a := &dockedResourceActions{revision: 1, scope: "bot"}
			a.generation, a.catalog = 1, 1
			turns := []Turn{reviewTurn()}
			row := &turns[0]
			row.Reply.Status = status
			row.Segments = []Segment{
				{Inputs: []Input{{ID: "review", User: "Check"}}},
				{From: 1, Inputs: []Input{{ID: "next", User: "Continue"}}},
			}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				DockedSlot(c, s, "bot", "chat", turns, session, a, nil)
			}, 1080, 1660, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			for i := range 6 {
				open := (i%2 == 0) == (status == Completed)
				checkRowRefresh(t, tt, false, func() { s.setWork("chat", "work-review-segment-0", open) })
				a.generation++
				checkRowRefresh(t, tt, false, func() { s.UpdateSlot("bot", "chat", turns, session, a) })
				if !tt.HasText("Passed") || tt.HasText("Inspect sources") != open || !tt.HasText("Continue") {
					t.Fatalf("stale panel disclosure at %d: %q", i, tt.Texts())
				}
			}
		})
	}
}
