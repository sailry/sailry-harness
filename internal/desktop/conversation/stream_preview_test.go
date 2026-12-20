package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStreamPreviewOwnership(t *testing.T) {
	for _, mode := range []string{"append", "projection"} {
		t.Run(mode, func(t *testing.T) {
			s := New()
			s.cache = &turnCache{previews: make(map[string]*streamPreview)}
			text := ui.NewSignal("short")
			mounted := ui.NewSignal(true)
			var read func() string
			tt := ui.NewTester(func() {
				c := ui.Current()
				ui.Show(mounted, func() {
					if mode == "append" {
						s.cache.stream = &mountedStream{text: text}
						read = s.streamSource(c, "answer", text.Peek(), true)
					} else {
						ui.DynamicOn(text.Get, func(src string) {
							read = s.streamSource(c, "answer", src, true)
						})
					}
				})
			}, 320, 240)
			defer tt.Close()
			tt.Frame()
			if read() != "short" {
				t.Fatal("short preview was delayed")
			}
			long := strings.Repeat("x", 1024)
			text.Set(long)
			tt.Frame()
			text.Set(long + "a")
			tt.Frame()
			text.Set(long + "ab")
			tt.Frame()
			if read() != long || tt.Timers() != 1 {
				t.Fatalf("expected one pending preview, got length %d and %d timers", len(read()), tt.Timers())
			}
			delay, ok := tt.NextTimer()
			if !ok || delay > streamPreviewInterval {
				t.Fatalf("unexpected preview deadline: %v", delay)
			}
			tt.Advance(delay)
			if read() != long+"ab" || tt.Timers() != 0 {
				t.Fatal("timer did not publish just the latest append")
			}
			text.Set(long + "abc")
			tt.Frame()
			if tt.Timers() != 1 {
				t.Fatal("expected a pending preview before unmount")
			}
			mounted.Set(false)
			tt.Frame()
			if tt.Timers() != 0 || len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
				t.Fatalf("timers=%d writes=%v untracked=%v static=%v", tt.Timers(), tt.OwnedWrites(), tt.Untracked(), tt.StaticEffects())
			}
		})
	}
}
