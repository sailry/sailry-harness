//go:build mygo1

package application

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (entry *desktopWindow) content(present kit.ConfirmationPresenter) mygo.Content {
	return ui.View(func() {
		c := ui.Current()
		kit.BindConfirmations(c, present)
		entry.app.View(c)
	})
}

func (entry *desktopWindow) bindUpdates() { entry.live.SetUpdate(entry.window.Update) }

func (entry *desktopWindow) refresh() {
	entry.window.Update(func() {
		if !entry.window.IsDestroyed() {
			entry.app.Notify()
		}
	})
}
