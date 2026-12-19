//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
)

// viewZoomShortcuts runs the zoom's keys as the window's (shortcuts): a
// focused element that takes one, such as the image viewer, keeps it, and
// a modal dialog holds them. A held key steps once.
func (a *App) viewZoomShortcuts(c *ui.Context) {
	for _, s := range viewZoomKeys {
		if c.Shortcut(s.Mods, s.Key) && !c.ShortcutRepeated() {
			// A visible 0 badge takes precedence over a quick zoom reset.
			if s.ID == ViewZoomReset && a.railHints[9] != "" {
				a.openRailPosition(c, 9)
				continue
			}
			a.runViewZoom(s.ID)
		}
	}
}
