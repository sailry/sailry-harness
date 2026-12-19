//go:build mygo1

package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func resultSwitchPaint(_ *ui.Context, width, height float32, paint func(*ui.Painter, ui.Rect)) {
	ui.Box().Style(style.Width(width), style.Height(height)).Draw(paint)
}
func collectResultSessions(r *Runtime) { r.collectMountedSessions() }
