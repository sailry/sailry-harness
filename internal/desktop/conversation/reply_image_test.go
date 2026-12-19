//go:build !mygo1

package conversation

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestStreamingReplyImagePlaceholder(t *testing.T) {
	s := New()
	text := "![Pending media](photo.gif) ![Second](other.png)"
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		row := ui.Column(c).Fill()
		row.Children(func() {
			s.replyMarkdown(c, row, "turn", text, true, false)
		})
	}, 600, 360)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"Pending media", "Second"} {
		n, ok := tt.AccessByRole(ui.RoleImage, label)
		if !ok || n.Bounds.W != replyTileSize(2) || n.Bounds.H != replyTileSize(2) {
			t.Errorf("expected a named tile without visible alt text for %q, got %+v", label, n.Bounds)
		}
	}

	first := bytes.Clone(tt.Image().Pix)
	text = "![New label](photo.gif) ![Changed](other.png)"
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, "New label"); !ok || !bytes.Equal(first, tt.Image().Pix) {
		t.Error("alternative text should change the accessible name only")
	}
}
