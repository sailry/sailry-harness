//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
)

// boringTile clips a full-bleed avatar picture to a circle of size.
func boringTile(c *ui.Context, picture func() *ui.SVG, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Clip().Children(func() {
		ui.Image(c, picture()).Fill().Fit(ui.Contain)
	})
}
