package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// DialogOptions selects the standard inset or edge-to-edge content panel.
type DialogOptions = kit.DialogOptions

// Dialog hosts module-owned content in the same modal surface as the Shell.
func Dialog(c *ui.Context, open *bool, content func(), options ...DialogOptions) ui.Element {
	return kit.Dialog(c, open, content, options...)
}
