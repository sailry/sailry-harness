//go:build !mygo1

package kit

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewFolderFollowsTheme(t *testing.T) {
	scheme, icon, color := "ocean", "folder", "none"
	tt := uitest.New(func(c *ui.Context) {
		theme.ApplyWithScheme(c, "", scheme, theme.Dark)
		ui.Column(c).Fill().Children(func() { ProjectOverviewGlyph(c, icon, color) })
	}, 49, 49, 2, "en", uitest.Quiet)
	capture := func() []byte { tt.Frame(); return bytes.Clone(tt.Image().Pix) }
	blue := capture()
	icon, color = "", ""
	if !bytes.Equal(blue, capture()) {
		t.Fatal("default appearance differs from a new project")
	}
	scheme = "everforest"
	green := capture()
	if bytes.Equal(blue, green) {
		t.Fatal("folder did not pick up the current theme accent")
	}
	icon, color = "folder", "red"
	if bytes.Equal(green, capture()) {
		t.Fatal("explicit project color lost")
	}
	icon = "terminal"
	if bytes.Equal(blue, capture()) {
		t.Fatal("explicit project icon lost")
	}
	scheme, icon, color = "ocean", "folder", "none"
	if !bytes.Equal(blue, capture()) {
		t.Fatal("switching back left a stale project appearance")
	}
}
