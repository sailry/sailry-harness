//go:build mygo1

package kit

import "github.com/egoist/mygo/ui"

var effectsOff = ui.NewSignal(false).OwnedWrite()

// SetEffects turns the theme's effects on or off (Settings › Appearance,
// the reference's theme_effects preference).
func SetEffects(on bool) { effectsOff.Set(!on) }

// moving reports whether theme motion is on: effects enabled, motion not
// reduced and the window showing.
func moving(c *ui.Context) bool {
	return !effectsOff.Get() && !c.Preferences().ReduceMotion && !c.WindowHidden().Get()
}
