//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func windowFixtureBranch() (func(bool), func(func(bool))) {
	var state bool
	return func(v bool) { state = v }, func(draw func(bool)) { draw(state) }
}
func fixtureSidebar(c *ui.Context, background bool, draw func()) {
	column := ui.Column(c).Fill()
	if background {
		column.Background(theme.Of(c).Sidebar)
	}
	column.Children(draw)
}
func fixtureDirectory(c *ui.Context, draw func()) {
	ui.Scroll(c).Fill().Padding(8, 12).Gap(4).Children(draw)
}
func moveInSidebar(tt *ui.Tester, x, y float32)       { tt.Move(x, y) }
func rightClickInSidebar(tt *ui.Tester, x, y float32) { tt.RightClickAt(x, y) }
