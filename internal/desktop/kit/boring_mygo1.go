//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// boringTile clips a full-bleed avatar picture to a circle of size.
func boringTile(c *ui.Context, picture func() *ui.SVG, size float32) ui.Element {
	return face(c, picture, func() s.Color { return s.Transparent }, size)
}
