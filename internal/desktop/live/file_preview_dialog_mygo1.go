//go:build mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

// Only a replacement preview mounts a new dialog. Attachment reads and file
// reads both publish their result to the same window-owned preview.
func mountFilePreview(c *ui.Context, app *shell.App, current func() *previewDialog, dismiss func()) {
	ui.DynamicOn(func() *previewDialog {
		if app != nil {
			app.Observe()
		}
		return current()
	}, func(p *previewDialog) {
		if p == nil {
			return
		}
		shown := p.file
		fileview.Dialog(c, "file-preview", &p.view, shown, &p.open, p.callbacks)
		if app != nil {
			ui.Watch(func() conversation.File {
				app.Observe()
				return p.file
			}, func(f, _ conversation.File) {
				if current() == p && p.open && f != shown {
					shown = f
					p.view.UpdateDialog(f, p.callbacks)
				}
			})
			ui.Watch(func() float64 {
				app.Observe()
				return p.view.Progress
			}, func(progress, _ float64) { p.view.SetProgress(progress) })
		}
		// The viewer clears the owner's flag on dismissal. Check only after
		// presented frames, and never retire a successor on a late close.
		ui.AfterFrame(func() {
			if current() == p && !p.open {
				dismiss()
			}
		})
	})
}
