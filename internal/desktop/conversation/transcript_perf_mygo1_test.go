//go:build mygo1

package conversation

import (
	"fmt"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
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
func transcriptPanes(s *State, turns []Turn, sessions []*Session, slots []*ui.Signal[string]) *ui.Tester {
	s.Split = len(slots) > 1
	return ui.NewTesterWith(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			for i := range slots {
				ui.Column().Key(i).Style(st.Grow(1), st.MinWidth(0), st.Height(st.Fill)).Children(func() {
					ui.DynamicOn(slots[i].Get, func(id string) { View(c, s, id, turns, sessions[i], still{}); Navigation(c, s) })
				})
			}
		})
	}, 1200, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}

func TestLongTranscriptSplitStream(t *testing.T) {
	turns := transcriptHistory(10000)
	tail := &turns[len(turns)-1].Reply
	tail.Status = Running
	tail.Phase = Generating
	tail.Blocks[0].Text = "StreamingStart"
	s := New()
	slots := []*ui.Signal[string]{ui.NewSignal("left"), ui.NewSignal("right")}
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
			first, last := s.lists[slot.Get()].layout.Visible()
			t.Logf("%s %s: visible=%d..%d built=%d", stage, slot.Peek(), first, last, len(seen[i]))
			if stage == "stream" && i == 1 {
				if len(seen[i]) != 0 {
					t.Fatalf("text append remounted %d rows", len(seen[i]))
				}
			} else if len(seen[i]) == 0 || len(seen[i]) > 16 {
				t.Fatalf("%s %s: built %d distinct turns", stage, slot.Peek(), len(seen[i]))
			}
			clear(seen[i])
		}
	}
	checkRows("open")
	left, right := s.List("left"), s.List("right")
	if !left.AtEnd() || !right.AtEnd() || !tt.HasText("StreamingStart") {
		t.Fatal("both panes must open at the latest reply")
	}
	left.ScrollTo(5000, st.Start)
	s.NotifySession("right")
	tt.Frame()
	checkRows("jump")
	before, ok := tt.Find(turns[5000].User)
	if !ok || left.AtEnd() {
		t.Fatal("missing reading position in the left pane")
	}
	tail.Blocks[0].Text += "\n\nStreamingDelta"
	s.NotifySession("left")
	s.NotifySession("right")
	tt.Frame()
	checkRows("stream")
	after, ok := tt.Find(turns[5000].User)
	if !ok || before.Y != after.Y || !right.AtEnd() || !tt.HasText("StreamingDelta") {
		t.Fatalf("stream moved the reader or missed the tail: before=%v after=%v", before, after)
	}

	slots[0].Set("other")
	tt.Frame()
	if a := s.anchors["left"]; a.row != 5000 || a.turn != turns[5000].ID {
		t.Fatalf("unexpected bookmark: %+v", a)
	}
	slots[0].Set("left")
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
				active := make([]*ui.Signal[string], panes)
				built := 0
				sess := &Session{RenderTurnResult: func(*ui.Context, string) { built++ }}
				for i := range active {
					active[i] = ui.NewSignal(slots[0][i])
				}
				tt := transcriptPanes(New(), turns, []*Session{sess, sess}, active)
				tt.Frame()
				built = 0
				step := 0
				b.ReportAllocs()
				for b.Loop() {
					step ^= 1
					for i := range active {
						active[i].Set(slots[step][i])
					}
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
	u := navigation{transcript: l, hover: 5000, active: 9000, muted: st.RGB(128, 128, 128)}
	tt := ui.NewTester(func() {
		ui.Box().Style(st.Size(st.Fill)).Draw(u.draw)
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

func TestNotifySessionTargetsOnlyMountedSession(t *testing.T) {
	s := New()
	turns := []Turn{{ID: "a", User: "initial", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "initial reply"}}}}}
	builds := [2]int{}
	sessions := [2]Session{}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			for i, id := range []string{"one", "two"} {
				sessions[i].RenderTurnResult = func(*ui.Context, string) { builds[i]++ }
				ui.Column().Style(st.Grow(1), st.MinWidth(0)).Children(func() { View(c, s, id, turns, &sessions[i], still{}) })
			}
		})
	}, 1200, 600)
	defer tt.Close()
	tt.Frame()
	if builds[0] == 0 || builds[1] == 0 {
		t.Fatal("both sessions must have mounted rows")
	}
	old := builds
	list := s.List("one").list
	turns[0].Reply.Blocks[0].Text += " token"
	s.NotifySession("one")
	tt.Advance(time.Second)
	if builds != old || list != s.List("one").list || !tt.HasText("initial reply token") {
		t.Fatalf("append rebuilt rows or missed text: %v -> %v, %q", old, builds, tt.Texts())
	}
	turns[0].Reply.Blocks[0].Text += " continued"
	sessions[0].ReadOnly = true
	s.NotifySession("one")
	tt.Frame()
	if builds[0] <= old[0] || builds[1] != old[1] {
		t.Fatalf("read-only change lost on append: %v -> %v", old, builds)
	}
	old = builds
	turns[0].Reply.Status = Completed
	s.NotifySession("one")
	tt.Frame()
	if builds[0] <= old[0] || builds[1] != old[1] || list != s.List("one").list {
		t.Fatalf("completion notified the wrong owner: %v -> %v", old, builds)
	}
}
