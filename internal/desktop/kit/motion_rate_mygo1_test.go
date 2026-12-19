//go:build mygo1

package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// MyGo paces custom drawing with timers, not a request on every refresh.
// Distinguish an active 15–60 Hz animation from a sweep sleeping between passes.
func motionDue(tt *ui.Tester) bool {
	d, ok := tt.NextTimer()
	return tt.FrameRequested() || ok && d <= 67*time.Millisecond
}

// Tester.Advance includes a final 16 ms frame. Align samples with the
// drawing's clock rather than a wall clock or the number of refreshes.
const testerFrame = 16 * time.Millisecond

// A retained tester reuses unrelated drawings. Count frames actually painted
// instead of adding a sibling witness that would itself need to be dirtied.
func motionPaints(tt *ui.Tester, d time.Duration) int {
	before := tt.Stats().Frames
	tt.Advance(d - testerFrame)
	return tt.Stats().Frames - before
}
