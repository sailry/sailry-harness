package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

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

func IconButton(c *ui.Context, icon *ui.SVG, label string, size float32, selected bool) ui.Element {
	return kit.IconButton(c, icon, label, size, selected)
}

func FileTreeBusy(c *ui.Context) { kit.Busy(c) }
