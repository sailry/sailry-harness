package conversation

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestReplyListTracksEmbedPermission(t *testing.T) {
	allowed := ui.NewSignal(noEmbeds)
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
	allowed.Set(allEmbeds)
	w.Frame()
	if mounts != 1 || !w.HasText("first") || !w.HasText("third") {
		t.Fatalf("list update: mounts=%d texts=%q", mounts, w.Texts())
	}
	if resolved != 1 || !w.HasText("preview.png") {
		t.Fatalf("enabled list image: resolutions=%d texts=%q", resolved, w.Texts())
	}
	allowed.Set(noEmbeds)
	w.Frame()
	if resolved != 1 || w.HasText("preview.png") || !w.HasText("third") {
		t.Fatalf("disabled list image: resolutions=%d texts=%q", resolved, w.Texts())
	}
	if len(w.Untracked())+len(w.OwnedWrites())+len(w.StaticEffects())+len(w.StoreWrites()) != 0 {
		t.Fatalf("reads=%v writes=%v static=%v store=%v", w.Untracked(), w.OwnedWrites(), w.StaticEffects(), w.StoreWrites())
	}
}

func TestReplyStreamBindsMarkdownBlocksToTranscript(t *testing.T) {
	const fence = "```probe\nfirst\n```\n\n"
	text := ui.NewSignal("Prelude\n\n")
	s := New()
	blocks := func(label string) map[string]func(*ui.Context, string, string) bool {
		return map[string]func(*ui.Context, string, string) bool{
			"probe": func(_ *ui.Context, session, code string) bool {
				ui.Text(label + ":" + session)
				return true
			},
		}
	}
	s.MarkdownBlocks = blocks("window")
	w := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			for _, id := range []string{"first", "second", "history", "ordinary"} {
				s.renderSession = id
				sess := &Session{ReadOnly: id == "history"}
				if id != "ordinary" {
					sess.MarkdownBlocks = blocks(id)
				}
				s.listOf(id).frame = transcriptFrame{state: s, id: id, session: sess}
				row := ui.Column().Key(id).Style(style.Width(style.Fill))
				row.Children(func() {
					s.replyMarkdownStream(c, row, "turn", text.Get, func() bool { return true }, func() replyEmbeds { return noEmbeds })
				})
			}
		})
	}, 600, 500, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(w.Close)
	w.Frame()
	text.Set("Prelude\n\n" + fence + "tail")
	w.Frame()
	for _, want := range []string{"first:first", "second:second", "window:history", "window:ordinary"} {
		if !w.HasText(want) {
			t.Fatalf("missing %q in %q", want, w.Texts())
		}
	}
}

func TestReplyFenceFollowsPreviewAndWritableTransitions(t *testing.T) {
	s := New()
	blocks := func(label string) map[string]func(*ui.Context, string, string) bool {
		return map[string]func(*ui.Context, string, string) bool{
			"probe": func(*ui.Context, string, string) bool { ui.Text(label); return true },
		}
	}
	s.MarkdownBlocks = blocks("Read only")
	sess := &Session{ReadOnly: true}
	turns := []Turn{{ID: "turn", User: "Question", Reply: Reply{Status: Completed,
		Blocks: []Block{{Kind: TextBlock, Text: "```probe\nquestion\n```"}},
	}}}
	act := &still{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		View(c, s, "session", turns, sess, act)
	}, 720, 480, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	for _, readOnly := range []bool{true, false, true} {
		sess.ReadOnly = readOnly
		if !readOnly {
			sess.MarkdownBlocks = blocks("Writable")
		}
		s.UpdateSession("session", turns, sess, act)
		tt.Frame()
		if tt.HasText("Read only") != readOnly || tt.HasText("Writable") == readOnly {
			t.Fatalf("readOnly=%t texts=%q", readOnly, tt.Texts())
		}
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
			s.replyMarkdownStream(c, row, "turn", text.Get, streaming.Get, func() replyEmbeds {
				if streaming.Get() {
					return noEmbeds
				}
				return allEmbeds
			})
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
