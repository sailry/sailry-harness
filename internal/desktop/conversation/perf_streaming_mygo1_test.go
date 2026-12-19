//go:build mygo1

package conversation_test

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestPerfStreamingFrames(t *testing.T) {
	turns, frames := 100, 300
	switch os.Getenv("SAILRY_PERF") {
	case "quick":
		turns, frames = 8, 60
	case "full", "soak":
	default:
		t.Skip("set SAILRY_PERF=quick, full or soak")
	}
	count := func(key string, fallback int) int {
		t.Helper()
		s := os.Getenv(key)
		if s == "" {
			return fallback
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			t.Fatalf("%s must be a positive integer, got %q", key, s)
		}
		return n
	}
	turns = count("SAILRY_PERF_TURNS", turns)
	frames = count("SAILRY_PERF_FRAMES", frames)

	// Keep the first preview scene's read and search outputs stable while
	// replacing only the Markdown answer at the end of the running turn.
	main := &preview.Conversation{ID: "stream", Turns: preview.PlainTurns("stream", turns, 0)}
	// Even a one-turn history must overflow the viewport for the scroll check.
	main.Turns[0] = tallHistoryTurn(main.Turns[0].ID)
	other := &preview.Conversation{ID: "review", Turns: preview.PlainTurns("review", turns, 1)}
	other.Turns = append(other.Turns, conversation.Turn{ID: "review/latest", User: "Review the pending changes", InputOnly: true})
	live := preview.PlainTurns("live", 1, 0)[0]
	live.Reply.Status = conversation.Running
	main.Turns = append(main.Turns, live)
	blocks := main.Turns[turns].Reply.Blocks
	answer := &blocks[len(blocks)-1]
	var text strings.Builder
	text.WriteString("### Row measurements\n\nThe **list** caches `height` by width.\n\n")
	answer.Text = text.String()

	active := main
	// Key the mount by session ID, as the shell does. A pointer key makes
	// the tester format both complete histories for its remake diagnostics.
	mounted := ui.NewSignal(active.ID)
	s := conversation.New()
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			ui.DynamicOn(mounted.Get, func(id string) {
				current := main
				if id == other.ID {
					current = other
				}
				conversation.View(c, s, id, current.Turns, &current.Session, noActions{})
				conversation.Navigation(c, s)
			})
		})
	}, 1024, 760)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	list := s.List(main.ID)
	if !list.AtEnd() || !tt.HasText("Row measurements") {
		t.Fatal("stream did not open at the latest answer")
	}

	// A sample is one synchronous tester update, including any settling
	// passes. Prepare deltas and inspect the UI outside both measurements.
	type sample struct {
		step    int
		elapsed time.Duration
		bytes   uint64
	}
	samples := make([]sample, frames)
	var before, after runtime.MemStats
	for i := range frames {
		marker := fmt.Sprintf("row%06d", i+1)
		if i%8 == 0 {
			text.WriteString("\n- Measured **rows**:")
		}
		text.WriteString(" " + marker)
		answer.Text = text.String()

		// Keep streaming in the background during a brief visit to another
		// session. Do not start a visit that cannot finish before the last frame.
		step := i % 30
		if i-step+5 > frames {
			step = 0
		}
		switch step {
		case 2:
			active = other
		case 3:
			active = main
		case 4:
			list.ScrollToEnd()
		}
		runtime.ReadMemStats(&before)
		start := time.Now()
		if mounted.Peek() != active.ID {
			mounted.Set(active.ID)
		} else {
			s.NotifySession(main.ID)
		}
		if step == 1 {
			tt.Scroll(ui.Point{X: 500, Y: 300}, 0, -400)
		} else {
			tt.Frame()
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		samples[i] = sample{step, elapsed, after.TotalAlloc - before.TotalAlloc}

		switch step {
		case 2:
			if !tt.HasText(other.Turns[turns].User) || !s.HasTranscriptAnchor(main.ID) {
				t.Fatalf("frame %d: session switch lost the review or reading position", i)
			}
		case 1, 3:
			list = s.List(main.ID)
			if list.AtEnd() {
				t.Fatalf("frame %d: expected a scrolled transcript", i)
			}
		default:
			if !list.AtEnd() || !tt.HasText(marker) {
				t.Fatalf("frame %d: latest answer missing %s or no longer following", i, marker)
			}
		}
	}
	var peak uint64
	for _, v := range samples {
		peak = max(peak, v.bytes)
		ms := float64(v.elapsed) / float64(time.Millisecond)
		t.Logf("PERF %s %.6f", "stream_frame_ms", ms)
		t.Logf("PERF %s %.6f", "stream_alloc_bytes_per_frame", float64(v.bytes))
		switch v.step {
		case 1, 4: // Scroll and jump updates only contribute to the overall metrics.
		case 2, 3:
			t.Logf("PERF %s %.6f", "switch_alloc_bytes", float64(v.bytes))
			t.Logf("PERF %s %.6f", "switch_update_ms", ms)
		default:
			t.Logf("PERF %s %.6f", "steady_alloc_bytes", float64(v.bytes))
			t.Logf("PERF %s %.6f", "steady_update_ms", ms)
		}
	}
	t.Logf("PERF %s %.6f", "peak_alloc_bytes", float64(peak))
}
