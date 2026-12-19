//go:build mygo1

package kit

import "github.com/egoist/mygo/ui"

// SetModelSelection shares the window's cancellation with product menu rows.
func (o *MenuOptions) SetModelSelection(kind ModelKind, current string) {
	o.SetModelPicker(kind, current, nil)
}

// SetModelPicker offers a menu to the assembly renderer. The catalog is
// requested only on open, and only when a replacement is installed.
func (o *MenuOptions) SetModelPicker(kind ModelKind, current string, options func() ModelSelectProps) {
	o.modelPicker = func(c *ui.Context, id string, open *ui.Signal[bool]) bool {
		if kind == "" {
			return false
		}
		// The selection service owns a boolean ticket and can close it from
		// its renderer independently of the native menu's open signal.
		active := true
		selection := TrackModelSelection(c, &active, ModelSelectionRequest{Owner: id, Placement: "menu", Model: current, Kinds: []ModelKind{kind}})
		if selection == nil {
			return false
		}
		// TrackModelSelection retires its ticket when the popup unmounts.
		// Conversely, committing or cancelling a live ticket hides the menu.
		selection.onFinish = func() { open.Set(false) }
		if options == nil || !HasModelPicker(c) {
			return false
		}
		props := options()
		props.Model, props.Kinds = current, []ModelKind{kind}
		props.SelectionOwner, props.Placement = id, "menu"
		return RenderModelPicker(c, &active, props)
	}
}
