//go:build mygo1

package shell

import "github.com/egoist/mygo/ui"

// These keys are fixed. A focused viewer or a modal takes them before the window.
func (a *App) viewZoomShortcuts(c *ui.Context) {
	for _, key := range viewZoomKeys {
		ui.Shortcut(key.Mods, key.Key, func() {
			if c.ShortcutRepeated() || a.Settings.Keys.Recording() {
				return
			}
			if key.ID == ViewZoomReset && a.railHints[9] != "" {
				a.openRailPosition(c, 9)
			} else {
				a.runViewZoom(key.ID)
			}
			a.Notify()
		})
	}
}
