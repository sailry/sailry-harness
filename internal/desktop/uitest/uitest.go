package uitest

import "github.com/egoist/mygo/ui"

// Scale is the device pixel ratio used by non-pixel desktop tests to cut
// software rasterization cost while keeping DIP layout and hit-testing exact.
const Scale float32 = 0.125

// Quiet disables translucency and motion for tests that do not check frost or
// animations.
var Quiet = ui.TesterOptions{
	Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true},
}

// Fast creates a quiet tester at Scale for tests that do not inspect pixels or
// animation frames.
func Fast(view func(*ui.Context), width, height int, locale string) *ui.Tester {
	return New(view, width, height, Scale, locale, Quiet)
}
