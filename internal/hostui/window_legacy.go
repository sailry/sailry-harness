//go:build !mygo1

package hostui

import "github.com/egoist/mygo"

type windowUpdates struct{}

func (windowUpdates) notify(win *mygo.Window) {
	if win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}
}
