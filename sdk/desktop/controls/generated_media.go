package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

const GeneratedMediaRadius = kit.GeneratedMediaRadius

// GeneratedMediaRow also supports hosts that deliver several outputs in one result.
func GeneratedMediaRow(c *ui.Context, kind string, count int, draw func(*ui.Context, int)) {
	kit.GeneratedMediaRow(c, kind, count, draw)
}

func GeneratedMediaStage(c *ui.Context, width, height float32) ui.Element {
	return kit.GeneratedMediaStage(c, width, height)
}

func GeneratedMediaPlaceholder(c *ui.Context, stage ui.Element, icon *ui.SVG, label string) {
	kit.GeneratedMediaPlaceholder(c, stage, icon, label)
}
