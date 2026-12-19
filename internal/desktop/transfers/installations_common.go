package transfers

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

func entryLabels(c *ui.Context, e Entry) (status, detail, label string) {
	phase := i18n.T(c, e.Label())
	if !e.Connected && !e.Terminal() {
		phase = i18n.T(c, "installation_offline", "phase", phase)
	}
	where := i18n.T(c, "installation_node")
	if e.Controller {
		where = i18n.T(c, "installation_controller")
	}
	status = phase + ", " + where
	measure := e.Measure()
	if measure != "" {
		status += ", " + measure
		if e.Speed > 0 {
			status += ", " + i18n.T(c, "installation_speed", "value", formatMiB(e.Speed))
		}
	}
	detail = e.Title + "\n" + status
	if e.Error != "" {
		detail += "\n" + e.Error
	}
	label = phase
	if e.Active() && e.Connected && measure != "" {
		label = measure
	}
	return status, detail, label
}

// circle is a circle from its top, clockwise.
func circle(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	path := &ui.Path{}
	path.MoveTo(cx, cy-r)
	path.CubeTo(cx+r*k, cy-r, cx+r, cy-r*k, cx+r, cy)
	path.CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r)
	path.CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy)
	path.CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
	return path
}
