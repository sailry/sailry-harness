package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// FormDialog hosts a native module's fields inside the Shell's standard dialog.
// The Shell provides the backdrop, keyboard dismissal, header and action row.
func FormDialog(c *ui.Context, open *bool, title string, body, actions func()) {
	kit.Dialog(c, open, func() {
		kit.DialogHeader(c, title)
		body()
		if actions != nil {
			kit.DialogFooter(c, actions)
		}
	})
}
