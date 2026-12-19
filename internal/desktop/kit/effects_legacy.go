//go:build !mygo1

package kit

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

var effectsOff atomic.Bool

// SetEffects turns the theme's effects on or off (Settings › Appearance,
// the reference's theme_effects preference).
func SetEffects(on bool) { effectsOff.Store(!on) }

// moving reports whether theme motion is on: effects enabled, motion not
// reduced and the window showing.
func moving(c *ui.Context) bool {
	return !effectsOff.Load() && !c.Preferences().ReduceMotion && !c.WindowHidden()
}
