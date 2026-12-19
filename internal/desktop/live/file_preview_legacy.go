//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
)

// renderFilePreview draws the preview dialog while it is open; closing it
// stops a read still running.
func (r *Runtime) renderFilePreview(c *ui.Context) {
	preview := r.localRuntime().filePreview
	if preview == nil {
		return
	}
	if preview.open {
		fileview.Dialog(c, "file-preview", &preview.view, preview.file, &preview.open, preview.callbacks)
	}
	if !preview.open {
		r.localRuntime().invalidateFilePreview(nil)
	}
}
