//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestReplyingRingAndScrollFadeMask(t *testing.T) {
	tt := ui.NewTester(func() {
		c := ui.Current()
		ReplyingRing(c, 32, func() {
			ui.Text("Bot")
		})
		ui.Row().Key("inline").Style(s.Size(28, 28)).Children(func() {
			ReplyingRing(c, 28, nil)
		})
		row := ui.Row().Key("fade").Style(s.Overflow(s.ScrollX), s.Width(120))
		ScrollFadeMask(row, 12, 80, 90, 0.06)
	}, 240, 120)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("Bot") {
		t.Fatal("expected child inside ReplyingRing to render")
	}
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("Bot") {
		t.Fatal("expected child inside ReplyingRing to render in dark mode")
	}
}
