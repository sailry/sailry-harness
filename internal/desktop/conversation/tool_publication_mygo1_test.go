//go:build mygo1

package conversation

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestOnlyCompletedReplyResolvesMarkdownCards(t *testing.T) {
	state := New()
	var resolved bool
	state.Embed = func(_, dest, label string, image bool) (Embed, bool) {
		resolved = true
		return Embed{File: &File{ID: "export", Path: dest}}, true
	}
	turns := []Turn{{ID: "reply", User: "Export", Reply: Reply{Blocks: []Block{{Kind: TextBlock, Text: "[Report](report.pdf)"}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, nil, &previewCardActions{}) })
	}, 800, 640)
	tt.SetLocale("en")
	for _, status := range []RunStatus{Running, Stopping, Unsynced, Failed, Cancelled, Completed, Running} {
		turns[0].Reply.Status, resolved = status, false
		state.NotifySession("session")
		tt.Frame()
		tt.Frame()
		if resolved != (status == Completed) {
			t.Fatalf("status %d: resolved = %v", status, resolved)
		}
	}
}

func TestToolPublicationOpensCapturedFile(t *testing.T) {
	for _, compact := range []bool{false, true} {
		s := New()
		s.CompactDisplay = compact
		a := &previewCardActions{}
		file := File{ID: "published/turn/entry/0/0", Path: "preview.html", Document: true, Interactive: true}
		call := Call{ID: "write", Name: "write_brief", Label: "Write preview", Output: &Output{Publications: []File{file}}, Load: func(apply func(*Output)) func() {
			apply(&Output{Text: "Details"})
			return func() {}
		}}
		turns := []Turn{{ID: "turn", User: "Check", Reply: Reply{Status: Running, Blocks: []Block{{Kind: ToolsBlock, Calls: []Call{call}}}}}}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, s, "session", turns, nil, a) })
		}, 800, 640)
		tt.SetLocale("en")
		tt.Frame()
		tt.Frame()
		if tt.HasText(file.Path) {
			t.Fatal("tool result opened automatically")
		}
		if err := tt.Click(call.Label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if !tt.HasText("Details") || a.opened != "" {
			t.Fatalf("unexpected open disclosure: %v", tt.Texts())
		}
		if err := tt.Click(file.Path); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.opened != file.ID {
			t.Fatalf("compact=%v: opened %q", compact, a.opened)
		}
	}
}
