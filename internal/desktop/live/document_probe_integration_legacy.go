//go:build darwin && integration && !mygo1

package live

import (
	"fmt"
	"github.com/egoist/mygo/ui"
)

func (p *documentProbe) probeContent(draw func(*ui.Context) bool) *ui.Content {
	return ui.View(func(c *ui.Context) {
		p.drainProbe(c)
		if p.mode == "" {
			ui.Row(c).Grow(1)
		} else if !draw(c) {
			p.failure = fmt.Errorf("%s preview unavailable", p.mode)
		}
		p.checkProbeFrame()
	})
}
