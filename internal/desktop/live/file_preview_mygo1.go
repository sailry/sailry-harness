//go:build mygo1

package live

import "github.com/egoist/mygo/ui"

func (r *Runtime) renderFilePreview(c *ui.Context) {
	root := r.localRuntime()
	current := func() *previewDialog {
		if p := root.filePreview; p != nil {
			return &p.previewDialog
		}
		return nil
	}
	if c == nil {
		if p := current(); p != nil && !p.open {
			root.invalidateFilePreview(nil)
		}
		return
	}
	mountFilePreview(c, root.App, current, func() { root.invalidateFilePreview(nil) })
}
