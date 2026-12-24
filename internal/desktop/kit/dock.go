package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// DockMin is the least length a dock pane keeps when its neighbour is
// resized.
const DockMin = 120

// dockShares raises undersized slots to their minimum, borrowing only
// from the space above other slots' minima. Resizing the window alone
// leaves the user's saved proportions intact.
func dockShares(sizes, minimums []float32, room float32) []float32 {
	if room <= 0 {
		return sizes
	}
	var deficit, spare float32
	for i, share := range sizes {
		delta := share*room - minimums[i]
		deficit += max(-delta, 0)
		spare += max(delta, 0)
	}
	if deficit == 0 || spare == 0 {
		return sizes
	}
	out := make([]float32, len(sizes))
	for i, share := range sizes {
		floor := minimums[i] / room
		out[i] = floor + max(share-floor, 0)*max(1-deficit/spare, 0)
	}
	return out
}

// resizeDock moves only the two shares on either side of the handle.
func resizeDock(vertical bool, sizes, minimums []float32, i int, room, d float32) bool {
	if d == 0 || room <= 0 {
		return false
	}
	pair := sizes[i-1] + sizes[i]
	left, right := float32(DockMin), float32(DockMin)
	if !vertical {
		left, right = minimums[i-1], minimums[i]
	}
	if pair*room <= left+right {
		return false
	}
	first := min(max(sizes[i-1]+d/room, left/room), pair-right/room)
	if first == sizes[i-1] {
		return false
	}
	sizes[i-1], sizes[i] = first, pair-first
	return true
}

type dockKey struct{ i int }

// Zone is where a dragged pane drops on another: beside it on a side, or over
// it at the centre.
type Zone int

const (
	ZoneCenter Zone = iota
	ZoneLeft
	ZoneRight
	ZoneTop
	ZoneBottom
)

// ZoneAt is the zone of a point within a w by h pane: within 35% of the left
// or right edge a side, then within 35% of the top or bottom, else the
// centre.
func ZoneAt(x, y, w, h float32) Zone {
	switch {
	case x < w*0.35:
		return ZoneLeft
	case x > w*0.65:
		return ZoneRight
	case y < h*0.35:
		return ZoneTop
	case y > h*0.65:
		return ZoneBottom
	}
	return ZoneCenter
}

// zoneRect is the part of a w by h pane a drop at z fills: the half on its
// side, or all of it.
func zoneRect(z Zone, w, h float32) ui.Rect {
	switch z {
	case ZoneLeft:
		return ui.Rect{W: w / 2, H: h}
	case ZoneRight:
		return ui.Rect{X: w / 2, W: w / 2, H: h}
	case ZoneTop:
		return ui.Rect{W: w, H: h / 2}
	case ZoneBottom:
		return ui.Rect{Y: h / 2, W: w, H: h / 2}
	}
	return ui.Rect{W: w, H: h}
}

// dockMotion moves the drop placeholder between zones, as Kit's
// spring_move does.
var dockMotion = ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0, 0, 1)}

// DockTrack keeps the current geometry of a manually placed split axis.
type DockTrack struct {
	Vertical        bool
	Sizes, Minimums []float32
	Room            float32
}

func (t DockTrack) Shares() []float32 {
	if t.Vertical {
		return t.Sizes
	}
	return dockShares(t.Sizes, t.Minimums, t.Room)
}

func (t DockTrack) Resize(i int, delta float32) bool {
	shares := t.Shares()
	if !resizeDock(t.Vertical, shares, t.Minimums, i, t.Room, delta) {
		return false
	}
	copy(t.Sizes, shares)
	return true
}
