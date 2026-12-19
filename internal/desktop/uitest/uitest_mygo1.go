//go:build mygo1

package uitest

import "github.com/egoist/mygo/ui"

// New mounts view with scale (1 when <= 0) and locale in effect from its
// first frame. Register t.Cleanup(tt.Close) to dispose the window's bindings.
func New(view func(*ui.Context), width, height int, scale float32, locale string, opts ui.TesterOptions) *ui.Tester {
	mount := func() { view(ui.Current()) }
	w, h := float32(width), float32(height)
	if (scale <= 0 || scale == 1) && locale == "" {
		return ui.NewTesterWith(mount, w, h, opts)
	}

	// TesterOptions has no scale or locale. Keep the window empty until both
	// setters have run, then open the branch once for the window's lifetime.
	ready := ui.NewSignal(false)
	tt := ui.NewTesterWith(func() {
		ui.Show(ready.Get, mount)
	}, w, h, opts)
	if scale > 0 && scale != 1 {
		tt.SetScale(scale)
	}
	if locale != "" {
		tt.SetLocale(locale)
	}
	ready.Set(true)
	tt.Frame()
	return tt
}
