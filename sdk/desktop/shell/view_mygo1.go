//go:build mygo1

package shell

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (w *Window) content() *ui.Content {
	return ui.View(func() { w.View(ui.Current()) })
}

func (w *Window) View(c *ui.Context) {
	theme.Apply(c, "", theme.System)
	background := style.Dynamic(func() style.Attr { return style.Background(theme.Of(c).Background) })
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), background).Children(func() {
		if w.root != nil {
			w.root(c)
		}
	})
}
