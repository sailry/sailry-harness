package live

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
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

func dragTreeFolder(t *testing.T, x *conversationActions, project *panel.Project) {
	t.Helper()
	tt := mountFixtureWindow(t, func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Gap(10)).Children(func() {
			ui.Box().Style(style.Size(80, 30)).Drag(panel.FileDrag{Source: project, Directory: true, Path: "src/My folder"})
			surface := ui.Box().Style(style.Size(160, 70))
			x.bindFolderDrop(surface, func(bool) {}, func(ref composer.Reference) { x.comp.InsertReference(ref) })
		})
	}, 200, 150, "", ui.TesterOptions{})
	tt.Press(ui.Point{X: 10, Y: 10}, 0)
	tt.MoveTo(ui.Point{X: 35, Y: 15})
	tt.MoveTo(ui.Point{X: 50, Y: 75})
	tt.Release(ui.Point{X: 50, Y: 75})
	tt.Frame()
}
