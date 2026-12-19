//go:build !mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestReplyingRingAndScrollFadeMask(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		ReplyingRing(c, 32, func() {
			ui.Text(c, "Bot")
		})
		ui.Row(c.Key("inline")).Size(28, 28).Children(func() {
			ReplyingRing(c, 28, nil)
		})
		row := ui.ScrollHorizontal(c.Key("fade")).Width(120)
		ScrollFadeMask(row, 12, 80, 90, 0.06)
	}, 240, 120)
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
