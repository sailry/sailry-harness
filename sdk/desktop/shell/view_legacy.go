//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (w *Window) content() *ui.Content { return ui.View(w.View) }

func (w *Window) View(c *ui.Context) {
	theme.Apply(c, "", theme.System)
	ui.Column(c).Fill().Background(theme.Of(c).Background).Children(func() {
		if w.root != nil {
			w.root(c)
		}
	})
}
