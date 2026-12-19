//go:build !mygo1

package live

import "github.com/egoist/mygo/ui"

func resultSwitchPaint(c *ui.Context, width, height float32, paint func(*ui.Painter, ui.Rect)) {
	ui.Box(c).Size(width, height).Draw(paint)
}
func collectResultSessions(*Runtime) {}
