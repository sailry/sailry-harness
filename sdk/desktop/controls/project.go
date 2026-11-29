package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// ProjectGlyph draws the project's configured icon in its appearance color.
func ProjectGlyph(c *ui.Context, icon, color string, size float32) ui.Element {
	return kit.ProjectGlyph(c, icon, color, size)
}

// ProjectBadge displays a project's name and configured glyph in a neutral badge.
func ProjectBadge(c *ui.Context, icon, color, name string) ui.Element {
	return kit.ProjectBadge(c, icon, color, name)
}
