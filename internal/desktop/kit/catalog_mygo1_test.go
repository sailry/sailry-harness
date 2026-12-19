//go:build mygo1

package kit

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestCatalogEditorFormPlacement(t *testing.T) {
	uitest.Parallel(t)
	for _, width := range []int{1080, 680} {
		open := ui.NewSignal(true)
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			control := func(name string) func() {
				return func() { ui.ButtonBase().Key(name).Style(s.Size(100, 32)).Label(name) }
			}
			CatalogEditor(c, open, "Edit", "Example", func() {}, control("Fields"), control("Items"), control("Save"))
		}, width, 800, "en")
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		bounds := func(name string) ui.Rect {
			n, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("width %d: missing %s", width, name)
			}
			return n.Bounds
		}
		fields, items, save := bounds("Fields"), bounds("Items"), bounds("Save")
		if width == 1080 && fields.X <= items.X+items.W {
			t.Fatal("wide form must be on the right")
		}
		if width == 680 && fields.Y+fields.H >= items.Y {
			t.Fatal("narrow form must come first")
		}
		if save.Y < max(fields.Y+fields.H, items.Y+items.H) {
			t.Fatal("footer overlaps fields")
		}
	}
}

// Check the painted frames, since a stationary scene can still request redraws.
func TestCatalogMotion(t *testing.T) {
	for _, editor := range []bool{false, true} {
		open := ui.NewSignal(true)
		tt := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			if editor {
				CatalogEditor(c, open, "Choose", "", func() {}, func() { ui.Box().Style(s.Height(100)) }, nil, nil)
			} else {
				CatalogBanner(c, "market", "Market", nil)
			}
		}, 810, 320, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		for _, reduce := range []bool{false, true} {
			tt.SetPreferences(ui.Preferences{ReduceTransparency: true, ReduceMotion: reduce})
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			before := bytes.Clone(tt.Image().Pix)
			tt.Advance(750 * time.Millisecond)
			tt.Frame()
			if still := bytes.Equal(before, tt.Image().Pix); still != (editor || reduce) {
				t.Fatalf("editor=%v, reduced=%v, still=%v", editor, reduce, still)
			}
		}
	}
}
