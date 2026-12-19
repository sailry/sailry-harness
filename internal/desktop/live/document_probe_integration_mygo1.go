//go:build darwin && integration && mygo1

package live

import (
	"fmt"
	"github.com/egoist/mygo/ui"
)

func (p *documentProbe) probeContent(draw func(*ui.Context) bool) *ui.Content {
	return ui.View(func() {
		c := ui.Current()
		mode := ui.NewSignal(p.mode)
		ui.OnCleanup(p.delivery.bind(c.Post, func(map[string]struct{}) { p.drainProbe(c); mode.Set(p.mode) }))
		ui.DynamicOn(mode.Get, func(value string) {
			if value != "" && !draw(c) {
				p.failure = fmt.Errorf("%s preview unavailable", value)
			}
		})
		ui.AfterFrame(p.checkProbeFrame)
	})
}
