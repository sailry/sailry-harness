package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// DialogOptions selects the standard inset or edge-to-edge content panel,
// and what the close button does for a dialog with nested views.
type DialogOptions = kit.DialogOptions

// Dialog hosts module-owned content in the same modal surface as the Shell.
func Dialog(c *ui.Context, open *bool, content func(), options ...DialogOptions) ui.Element {
	return kit.Dialog(c, open, content, options...)
}

// FormDialog hosts a native module's fields inside the Shell's standard dialog.
// The Shell provides the backdrop, keyboard dismissal, header and action row.
func FormDialog(c *ui.Context, open *bool, title string, body, actions func()) {
	w, _ := c.Size()
	width := float32(380)
	if w > 0 {
		width = min(width, max(w-40-2*kit.DialogInset, 0))
	}
	kit.Dialog(c, open, func() {
		ui.Column(c.Key("form")).Width(width).Gap(12).Children(func() {
			kit.DialogHeader(c, title)
			body()
			if actions != nil {
				kit.DialogFooter(c, actions)
			}
		})
	})
}
