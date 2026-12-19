//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A Subtle trigger is 32 high in either theme, its icon and label on one
// row; with a width cap and an arrow it shrinks in a narrow row, truncating
// only its label, and keeps its accessible name apart from what it shows.
func TestSubtleTriggerSizesAndTruncates(t *testing.T) {
	uitest.Parallel(t)
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		long := "一个名字非常非常非常长的项目"
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", mode)
			ui.Row().Style(s.Width(220), s.Gap(4), s.Align(s.Center)).Children(func() {
				Subtle(c, ui.ButtonBase().Key("plain"), SubtleProps{Text: "Plan", Icon: icons.Map})
				MenuButton(c, "capped", func(b ui.Element) {
					Subtle(c, b, SubtleProps{Text: long, Name: "Project", Arrow: true, MaxWidth: 120})
				}, func(m *Menu) { m.Item("Other") })
				Subtle(c, ui.ButtonBase().Key("toggle").AccessSelected(true), SubtleProps{Text: "OCR", Selected: true})
			})
		}, 400, 120, "")
		t.Cleanup(tt.Close)
		tt.Frame()
		plain, ok := tt.AccessByRole(ui.RoleButton, "Plan")
		if !ok || plain.Bounds.H != 32 || plain.Bounds.W < 10+16+8+20+10 {
			t.Fatalf("mode %v: plain trigger %+v", mode, plain.Bounds)
		}
		capped, ok := tt.AccessByRole(ui.RoleMenuButton, "Project")
		if !ok || capped.Bounds.H != 32 || capped.Bounds.W > 120 || capped.Bounds.Y != plain.Bounds.Y {
			t.Fatalf("mode %v: capped trigger %+v beside %+v", mode, capped.Bounds, plain.Bounds)
		}
		toggle, ok := tt.AccessByRole(ui.RoleButton, "OCR")
		if !ok || toggle.Bounds.H != 32 || toggle.Bounds.Y != plain.Bounds.Y || toggle.Bounds.X < capped.Bounds.X+capped.Bounds.W {
			t.Fatalf("mode %v: toggle %+v after %+v", mode, toggle.Bounds, capped.Bounds)
		}
	}
}
