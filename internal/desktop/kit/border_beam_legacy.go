//go:build !mygo1

package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// BorderBeamLevel eases a box's beam toward shown while running, on el,
// and is how much of it shows now.
func BorderBeamLevel(el ui.Element, running bool) float32 {
	target := float32(0)
	if running {
		target = 1
	}
	return el.Animate("border-beam", target, BorderBeamFade)
}

// BorderBeamSweep draws a single-revolution (one-shot) border beam sweep
// starting at startedAt and ending cleanly after BorderBeamFastTurn.
func BorderBeamSweep(pt *ui.Painter, r ui.Rect, radius float32, startedAt time.Time, dark bool) {
	if startedAt.IsZero() || r.W <= 1.5 || r.H <= 1.5 {
		return
	}
	elapsed := pt.Now().Sub(startedAt)
	if elapsed < 0 || elapsed >= BorderBeamFastTurn {
		return
	}
	progress := float32(elapsed.Seconds() / BorderBeamFastTurn.Seconds())
	var level float32
	switch {
	case progress < 0.15:
		level = progress / 0.15
	case progress > 0.78:
		level = (1 - progress) / 0.22
	default:
		level = 1
	}
	if level <= 0 {
		return
	}
	turn := progress
	var hue float32
	if pt.Preferences().ReduceMotion {
		turn = 0
		pt.After(BorderBeamFastTurn - elapsed)
	} else {
		hue = 30 * float32(math.Sin(2*math.Pi*float64(progress)))
		pt.AnimationFrameRate(FPS)
	}
	drawBeam(pt, r, radius, level, dark, turn, hue)
}
