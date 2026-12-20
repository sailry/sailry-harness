package kit

import "github.com/egoist/mygo/ui"

// OnShortcutOnce runs a shortcut once per press. OnKey handlers run last
// registered first, so pass this event's repeat bit to OnShortcut and let it
// handle text input priority and consumption, including on repeats. The
// context's repeat flag only applies to window and overlay shortcuts.
func OnShortcutOnce(el ui.Element, mods ui.Modifiers, key ui.Key, run func()) {
	var repeat bool
	el.OnShortcut(mods, key, func() {
		if !repeat {
			run()
		}
	}).OnKey(func(ev ui.KeyEvent) bool {
		repeat = ev.Repeat
		return false
	})
}
