//go:build !mygo1

package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func testThemeWindow(t *testing.T, view func(*ui.Context)) {
	t.Helper()
	tt := ui.NewTester(view, 200, 100)
	tt.Frame()
}

func testThemed(c *ui.Context, theme *ui.Theme, view func()) {
	ui.Themed(c, theme).Children(view)
}

func showTestPreview(t *testing.T, art *Decoration) func() {
	t.Helper()
	show := true
	tt := ui.NewTester(func(c *ui.Context) {
		if show {
			art.BindPreview(ui.Box(c).Size(10, 10))
		}
	}, 20, 20)
	tt.Frame()
	return func() {
		show = false
		tt.Frame()
	}
}
