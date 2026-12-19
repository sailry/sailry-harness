// Package crychic holds Sailry's sound policy and native MyGo components.
package crychic

import (
	"math"

	"github.com/ELY-Open-Source/CrychicUI/sound"
)

// Setup mutes synthesized interaction cues before the first window opens.
// A muted cue returns before rendering sound or starting audio output.
func Setup() { sound.SetEnabled(false) }

// Unit keeps a share inside 0 to 1, a missing one (NaN) at 0: the components
// panic on a level, a progress or a played share outside it.
func Unit(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}
