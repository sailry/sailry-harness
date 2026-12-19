//go:build mygo1

package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Each mounted indicator owns its clock and path, including on paint-only frames.
func mark(c *ui.Context, size float32, cycle time.Duration, draw func(p *ui.Painter, r ui.Rect, path *ui.Path, cycles float64, still bool)) ui.Element {
	e := ui.Box().Style(s.Size(size), s.Shrink(0)).Role(ui.RoleProgress).Range(0, 1, -1)
	start := c.Now()
	var path ui.Path
	rate := activityRate(c, e)
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		if visible := visibleMotionRect(p, r); visible.W <= 0 || visible.H <= 0 {
			return
		}
		fps := rate()
		cycles := 0.0
		if fps > 0 {
			cycles = float64(p.Now().Sub(start)) / float64(cycle)
			p.AnimationFrameRate(fps)
		}
		draw(p, r, &path, cycles, fps == 0)
	})
	return e
}
