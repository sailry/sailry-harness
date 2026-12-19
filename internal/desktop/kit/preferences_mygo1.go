//go:build mygo1

package kit

import "github.com/egoist/mygo/ui"

// UI thread only. The root's first SetPreferences owns cleanup, never a
// temporary overlay or branch reading the window's preferences.
var windowPreferences = make(map[*ui.Context]*ui.Signal[Preferences])

func setWindowPreferences(c *ui.Context, p Preferences) {
	if current := windowPreferences[c]; current != nil {
		current.Set(p)
		return
	}
	windowPreferences[c] = ui.NewSignal(p)
	ui.OnCleanup(func() { delete(windowPreferences, c) })
}

func preferencesOf(c *ui.Context) Preferences {
	if current := windowPreferences[c]; current != nil {
		return current.Get()
	}
	return Preferences{}.withDefaults()
}
