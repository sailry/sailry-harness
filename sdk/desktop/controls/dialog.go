package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// DialogOptions selects the standard inset or edge-to-edge content panel,
// and what the close button does for a dialog with nested views.
type DialogOptions = kit.DialogOptions

// Snapped makes a Popover take its laid-out position and size immediately.
func Snapped(panel ui.Element) ui.Element {
	return kit.Snapped(panel)
}

// BorderBeam paints Sailry's traveling luminous perimeter beam along r's rounded
// edge, tuned for both dark and light surfaces.
func BorderBeam(pt *ui.Painter, r ui.Rect, radius, level float32, dark bool) {
	kit.BorderBeam(pt, r, radius, level, dark)
}

// DialogHeader renders a standard modal header with a title, keeping clear of
// Dialog's top-right close button and applying consistent spacing before the body.
func DialogHeader(c *ui.Context, title string) ui.Element {
	return kit.DialogHeader(c, title)
}

// DialogHeaderRow renders a horizontal modal header with standard close-button
// clearance and bottom spacing.
func DialogHeaderRow(c *ui.Context, fn func()) ui.Element {
	return kit.DialogHeaderRow(c, fn)
}

// DialogFooter renders a standard modal action row with consistent top spacing.
func DialogFooter(c *ui.Context, fn func()) ui.Element {
	return kit.DialogFooter(c, fn)
}
