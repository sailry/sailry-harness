package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func windowFixtureBranch() (func(bool), func(func(bool))) {
	state := ui.NewSignal(false)
	return func(v bool) { state.Set(v) }, func(draw func(bool)) { ui.DynamicOn(state.Get, draw) }
}
func fixtureSidebar(c *ui.Context, background bool, draw func()) {
	column := ui.Column().Style(style.Size(style.Fill))
	if background {
		column.Style(style.Background(func() style.Color { return theme.Of(c).Sidebar }))
	}
	column.Children(draw)
}
func fixtureDirectory(_ *ui.Context, draw func()) {
	ui.ScrollView().Style(style.Size(style.Fill), style.Padding(8, 12), style.Gap(4)).Children(draw)
}
func moveInSidebar(tt *ui.Tester, x, y float32)       { tt.MoveTo(ui.Point{X: x, Y: y}) }
func rightClickInSidebar(tt *ui.Tester, x, y float32) { tt.RightClickAt(ui.Point{X: x, Y: y}) }
