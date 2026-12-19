//go:build mygo1

package conversation

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestReplyStreamRetainsCompletedFence(t *testing.T) {
	const prefix = "```probe\nfirst\n```\n\n"
	text := ui.NewSignal(prefix + "a")
	streaming := ui.NewSignal(true)
	s := New()
	s.renderSession = "original"
	mounts := 0
	s.MarkdownBlocks = map[string]func(*ui.Context, string, string) bool{
		"probe": func(_ *ui.Context, session, code string) bool {
			mounts++
			if session != "original" || code != "first\n" {
				t.Fatalf("unexpected fence: %q in %q", code, session)
			}
			ui.Text("retained fence")
			return true
		},
	}
	w := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		row := ui.Column().Style(style.Size(style.Fill))
		row.Children(func() {
			s.replyMarkdownStream(c, row, "turn", text.Get, streaming.Get, func() bool { return !streaming.Get() })
		})
	}, 600, 300, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	w.Frame()
	s.renderSession = "other"
	for _, tail := range []string{"ab", "abc", "abcd"} {
		text.Set(prefix + tail)
		w.Frame()
		if mounts != 1 || !w.HasText("retained fence") || !w.HasText(tail) {
			t.Fatalf("tail %q: mounts=%d texts=%q", tail, mounts, w.Texts())
		}
	}
	streaming.Set(false)
	w.Frame()
	if !w.HasText("retained fence") || !w.HasText("abcd") {
		t.Fatalf("completion lost content: %q", w.Texts())
	}
}
