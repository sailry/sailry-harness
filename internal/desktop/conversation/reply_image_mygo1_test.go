//go:build mygo1

package conversation

import (
	"bytes"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestStreamingReplyImagePlaceholder(t *testing.T) {
	s := New()
	text := "![Pending media](photo.gif) ![Second](other.png)"
	src := ui.NewSignal(text)
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		row := ui.Column().Style(st.Size(st.Fill))
		row.Children(func() {
			s.replyMarkdownStream(c, row, "turn", src.Get, func() bool { return true }, func() bool { return false })
		})
	}, 600, 360, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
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
	src.Set("![New label](photo.gif) ![Changed](other.png)")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, "New label"); !ok || !bytes.Equal(first, tt.Image().Pix) {
		t.Errorf("alternative text should change the accessible name only: renamed=%v samePixels=%v", ok, bytes.Equal(first, tt.Image().Pix))
	}
}
