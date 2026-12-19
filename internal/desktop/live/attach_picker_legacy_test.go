//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func windowAccess(tt *ui.Tester, name string) (ui.AccessInfo, bool)  { return tt.Access(name) }
func pressAttachment(tt *ui.Tester, mods ui.Modifiers, x, y float32) { tt.ClickAtWith(mods, x, y) }
func dropAttachments(tt *ui.Tester, bounds ui.Rect, paths ...string) bool {
	return tt.DropFiles(bounds.X+bounds.W/2, bounds.Y+bounds.H/2, paths...)
}
func attachmentButton(c *ui.Context, label string, run func()) {
	if ui.ButtonBase(c).Size(80, 30).Label(label).Clicked() {
		run()
	}
}
func attachmentActions(c *ui.Context, draw func()) { ui.Row(c).Gap(8).Children(draw) }
func windowActions(t testing.TB, width, height int) func(func(*ui.Context)) {
	var apply func(*ui.Context)
	tt := mountFixtureWindow(t, func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		if apply != nil {
			action := apply
			apply = nil
			action(c)
		}
	}, width, height, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	return func(run func(*ui.Context)) { apply = run; tt.Frame() }
}
