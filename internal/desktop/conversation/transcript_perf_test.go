//go:build !mygo1

package conversation

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func transcriptHistory(n int) []Turn {
	turns := make([]Turn, n)
	for i := range turns {
		id := fmt.Sprintf("Message %05d", i)
		turns[i] = Turn{ID: id, User: id, Reply: Reply{Status: Completed, Blocks: []Block{
			{Kind: TextBlock, Text: "A **formatted** reply with `inline code`.\n\n- First item\n- Second item"},
		}}}
	}
	return turns
}

// Use the same geometry and content at every history length. Changing slots
// forces a fresh list without including tester or fixture creation in the cost.
func transcriptPanes(s *State, turns []Turn, sessions []*Session, slots []string) *ui.Tester {
	s.Split = len(slots) > 1
	return ui.NewTesterWith(func(c *ui.Context) {
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		ui.Row(c).Fill().Children(func() {
			for i := range slots {
				ui.Column(c.Key(i)).Grow(1).MinWidth(0).FillHeight().Children(func() {
					View(c, s, slots[i], turns, sessions[i], still{})
					Navigation(c, s)
				})
			}
		})
	}, 1200, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}

func TestLongTranscriptSplitStream(t *testing.T) {
	turns := transcriptHistory(10000)
	tail := &turns[len(turns)-1].Reply
	tail.Status = Running
	tail.Blocks[0].Text = "StreamingStart"
	s := New()
	slots := []string{"left", "right"}
	seen := []map[string]bool{{}, {}}
	sessions := make([]*Session, len(slots))
	for i := range slots {
		sessions[i] = &Session{RenderTurnResult: func(_ *ui.Context, id string) { seen[i][id] = true }}
	}
	tt := transcriptPanes(s, turns, sessions, slots)
	tt.Frame()
	checkRows := func(stage string) {
		t.Helper()
		for i, slot := range slots {
			first, last := s.lists[slot].layout.Visible()
			t.Logf("%s %s: visible=%d..%d built=%d", stage, slot, first, last, len(seen[i]))
			if len(seen[i]) == 0 || len(seen[i]) > 16 {
				t.Fatalf("%s %s: built %d distinct turns", stage, slot, len(seen[i]))
			}
			clear(seen[i])
		}
	}
	checkRows("open")
	left, right := s.List("left"), s.List("right")
	if !left.AtEnd() || !right.AtEnd() || !tt.HasText("StreamingStart") {
		t.Fatal("both panes must open at the latest reply")
	}
	left.ScrollTo(5000, ui.Start)
	tt.Frame()
	checkRows("jump")
	before, ok := tt.Find(turns[5000].User)
	if !ok || left.AtEnd() {
		t.Fatal("missing reading position in the left pane")
	}
	tail.Blocks[0].Text += "\n\nStreamingDelta"
	tt.Frame()
	checkRows("stream")
	after, ok := tt.Find(turns[5000].User)
	if !ok || before.Y != after.Y || !right.AtEnd() || !tt.HasText("StreamingDelta") {
		t.Fatalf("stream moved the reader or missed the tail: before=%v after=%v", before, after)
	}

	slots[0] = "other"
	tt.Frame()
	if a := s.anchors["left"]; a.row != 5000 || a.turn != turns[5000].ID {
		t.Fatalf("unexpected bookmark: %+v", a)
	}
	slots[0] = "left"
	tt.Frame()
	if r, ok := tt.Find(turns[5000].User); !ok || r.Y != before.Y || !right.AtEnd() {
		t.Fatalf("reopening left pane lost the reading position: %v", r)
	}
}

func BenchmarkTranscriptMount(b *testing.B) {
	for _, n := range []int{100, 10000} {
		turns := transcriptHistory(n)
		for _, panes := range []int{1, 2} {
			b.Run(fmt.Sprintf("turns=%d/panes=%d", n, panes), func(b *testing.B) {
				slots := [][]string{{"a", "b"}, {"c", "d"}}
				active := make([]string, panes)
				built := 0
				sess := &Session{RenderTurnResult: func(*ui.Context, string) { built++ }}
				copy(active, slots[0])
				tt := transcriptPanes(New(), turns, []*Session{sess, sess}, active)
				tt.Frame()
				built = 0
				step := 0
				b.ReportAllocs()
				for b.Loop() {
					step ^= 1
					copy(active, slots[step])
					tt.Frame()
				}
				b.ReportMetric(float64(built)/float64(b.N), "builds/op")
			})
		}
	}
}

func BenchmarkTranscriptRail(b *testing.B) {
	l := &transcriptList{}
	l.frame.turns = transcriptHistory(10000)
	u := navigation{transcript: l, hover: 5000, active: 9000, muted: ui.RGB(128, 128, 128)}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(u.draw)
	}, 1200, 640)
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
}

func BenchmarkTranscriptRestore(b *testing.B) {
	turns := transcriptHistory(10000)
	s := New()
	l := s.listOf("chat")
	l.frame = transcriptFrame{id: "chat", turns: turns}
	place := transcriptAnchor{turn: turns[9000].ID, row: 9000, inset: 12}
	s.rememberTranscript("chat", place)
	b.ReportAllocs()
	for b.Loop() {
		s.anchors["chat"] = place
		s.restoreTranscript(l)
	}
	if l.restoreRow != 9000 || l.restoreInset != 12 {
		b.Fatal("lost reading position")
	}
}
