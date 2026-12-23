package kit

import "github.com/egoist/mygo/ui"

// UI thread only. The root's first SetPreferences owns cleanup, never a
// temporary overlay or branch reading the window's preferences.
var windowPreferences = make(map[*ui.Context]*preferenceSignals)

// A message can contain hundreds of nodes. Keep the toast timeout out
// of the text-size dependency shared by every visible transcript row.
type preferenceSignals struct {
	toast *ui.Signal[uint64]
	size  *ui.Signal[uint8]
}

func setWindowPreferences(c *ui.Context, p Preferences) {
	if current := windowPreferences[c]; current != nil {
		current.toast.Set(p.ToastSeconds)
		current.size.Set(p.MessageTextSize)
		return
	}
	windowPreferences[c] = &preferenceSignals{ui.NewSignal(p.ToastSeconds), ui.NewSignal(p.MessageTextSize)}
	ui.OnCleanup(func() { delete(windowPreferences, c) })
}
