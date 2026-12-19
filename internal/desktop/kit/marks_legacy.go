//go:build !mygo1

package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// markTimer is how long a mark has run, and the path it draws with, its
// storage kept from frame to frame.
type markTimer struct {
	start time.Time
	path  ui.Path
}

type markKey struct{}

// mark creates a mark size across whose draw paints it cycles into its
// motion, at rest when still.
func mark(c *ui.Context, size float32, cycle time.Duration, draw func(p *ui.Painter, r ui.Rect, path *ui.Path, cycles float64, still bool)) ui.Element {
	fps := ActivityFrameRate(c)
	e := ui.Box(c).Size(size, size).Shrink(0).Role(ui.RoleProgress).Range(0, 1, -1)
	now := c.Now()
	k := ui.Local(e, markKey{}, func() markTimer { return markTimer{start: now} })
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		if visible := visibleMotionRect(p, r); visible.W <= 0 || visible.H <= 0 {
			return
		}
		cycles := 0.0
		if fps > 0 {
			cycles = float64(p.Now().Sub(k.start)) / float64(cycle)
			p.AnimationFrameRate(fps)
		}
		draw(p, r, &k.path, cycles, fps == 0)
	})
	return e
}
