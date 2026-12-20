package conversation

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestReplyListTracksEmbedPermission(t *testing.T) {
	allowed := ui.NewSignal(false)
	const start = "- first\n- ![second](preview.png)"
	text := ui.NewSignal(start)
	s := New()
	s.renderSession = "session"
	s.listOf(s.renderSession).frame = transcriptFrame{state: s, id: s.renderSession}
	mounts, resolved := 0, 0
	s.Embed = func(session, dest, label string, image bool) (Embed, bool) {
		if session != "session" || dest != "preview.png" || label != "second" || !image {
			t.Fatalf("unexpected embed: %q %q %q %t", session, dest, label, image)
		}
		resolved++
		return Embed{}, true
	}
	w := ui.NewTesterWith(func() {
		mounts++
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		row := ui.Column().Style(style.Size(style.Fill))
		row.Children(func() {
			s.replyMarkdownStream(c, row, "turn", text.Get, func() bool { return false }, allowed.Get)
		})
	}, 600, 300, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer w.Close()
	w.Frame()
	text.Set(start + "\n- third")
	w.Frame()
	if resolved != 0 {
		t.Fatal("resolved a list image before embeds were enabled")
	}
	allowed.Set(true)
	w.Frame()
	if mounts != 1 || !w.HasText("first") || !w.HasText("third") {
		t.Fatalf("list update: mounts=%d texts=%q", mounts, w.Texts())
	}
	if resolved != 1 || !w.HasText("preview.png") {
		t.Fatalf("enabled list image: resolutions=%d texts=%q", resolved, w.Texts())
	}
	allowed.Set(false)
	w.Frame()
	if resolved != 1 || w.HasText("preview.png") || !w.HasText("third") {
		t.Fatalf("disabled list image: resolutions=%d texts=%q", resolved, w.Texts())
	}
	if len(w.Untracked())+len(w.OwnedWrites())+len(w.StaticEffects())+len(w.StoreWrites()) != 0 {
		t.Fatalf("reads=%v writes=%v static=%v store=%v", w.Untracked(), w.OwnedWrites(), w.StaticEffects(), w.StoreWrites())
	}
}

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
