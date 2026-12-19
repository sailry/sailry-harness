//go:build mygo1

package kit

import "github.com/egoist/mygo/ui"

// The window root owns the signal. Reading it in a shorter-lived overlay
// must not transfer ownership of the demo flag to that overlay.
var windowDemo = make(map[*ui.Context]*ui.Signal[bool])

// SetDemo records whether this window shows demo data.
func SetDemo(c *ui.Context, on bool) {
	if demo := windowDemo[c]; demo != nil {
		demo.Set(on)
		return
	}
	windowDemo[c] = ui.NewSignal(on)
	ui.OnCleanup(func() { delete(windowDemo, c) })
}

// Demo reports whether the window shows demo data.
func Demo(c *ui.Context) bool {
	demo := windowDemo[c]
	return demo != nil && demo.Get()
}
