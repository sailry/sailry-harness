//go:build !mygo1

package application

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (entry *desktopWindow) content(present kit.ConfirmationPresenter) mygo.Content {
	return ui.View(func(c *ui.Context) {
		kit.BindConfirmations(c, present)
		entry.app.View(c)
	})
}

func (entry *desktopWindow) bindUpdates() {
	entry.live.SetInvalidate(entry.window.Invalidate)
	entry.live.SetUpdate(entry.window.Update)
}

func (entry *desktopWindow) refresh() { entry.window.Invalidate() }
