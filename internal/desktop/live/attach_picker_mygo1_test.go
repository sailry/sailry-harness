//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func windowAccess(tt *ui.Tester, name string) (ui.AccessInfo, bool) { return tt.AccessNamed(name) }
func pressAttachment(tt *ui.Tester, mods ui.Modifiers, x, y float32) {
	tt.HoldModifiers(mods)
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.HoldModifiers(0)
}
func dropAttachments(tt *ui.Tester, bounds ui.Rect, paths ...string) bool {
	return tt.DropFiles(bounds.Center(), paths...)
}
func attachmentButton(_ *ui.Context, label string, run func()) {
	ui.ButtonBase().Style(style.Size(80, 30)).Label(label).OnClick(run)
}
func attachmentActions(_ *ui.Context, draw func()) { ui.Row().Style(style.Gap(8)).Children(draw) }

// Post command-only test actions to a single mounted context. No redraw is
// needed to run the next action or deliver its completion.
func windowActions(t testing.TB, width, height int) func(func(*ui.Context)) {
	var context *ui.Context
	tt := mountFixtureWindow(t, func(c *ui.Context) { context = c; theme.Apply(c, "", theme.Light) }, width, height, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	return func(run func(*ui.Context)) { context.Post(func() { run(context) }); tt.Frame() }
}
