package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// GhostLook gives a button without a look Kit's ghost look: no border, the
// hover fill under the pointer and the active fill pressed or selected.
func GhostLook(c *ui.Context, b ui.Element, selected bool) ui.Element {
	return kit.GhostLook(c, b, selected)
}

// SecondaryLook gives a button without a look Kit's outline look: the same
// 1 DIP border in every state over the secondary button fills.
func SecondaryLook(c *ui.Context, b ui.Element) ui.Element { return kit.SecondaryLook(c, b) }

func Ghost(c *ui.Context, label string, selected bool) ui.Element {
	return kit.Ghost(c, label, selected)
}

// SubtleProps is what a Subtle trigger shows: its text, an optional icon,
// accessible name, color, selected state, trailing arrow and width cap.
type SubtleProps = kit.SubtleProps

// Subtle gives a button without a look (a MenuButton's trigger, a
// ButtonBase) the look of the conversation composer's mode and permission
// triggers.
func Subtle(c *ui.Context, b ui.Element, props SubtleProps) ui.Element {
	return kit.Subtle(c, b, props)
}

// IconButton is an icon-only ghost button named and tooltipped by label;
// it draws its own tooltip, so callers add none.
func IconButton(c *ui.Context, icon *ui.SVG, label string, size float32, selected bool) ui.Element {
	return kit.IconButton(c, icon, label, size, selected)
}

// IconButtonHint is an IconButton whose tooltip adds hint after the label.
func IconButtonHint(c *ui.Context, icon *ui.SVG, label, hint string, size float32, selected bool) ui.Element {
	return kit.IconButtonHint(c, icon, label, hint, size, selected)
}

func FileTreeBusy(c *ui.Context) { kit.Busy(c) }
