package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// TimelineItem is one chronological entry rendered by Timeline.
type TimelineItem = kit.TimelineItem

// Timeline renders a chronological vertical timeline with semantic rail nodes,
// aligned titles and timestamps, and optional note blocks.
func Timeline(c *ui.Context, key any, label string, items []TimelineItem) ui.Element {
	return kit.Timeline(c, key, label, items)
}
