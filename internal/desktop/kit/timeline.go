//go:build !mygo1

package kit

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// TimelineItem is one chronological entry rendered by Timeline.
type TimelineItem struct {
	Key   any
	Title string
	Time  string
	Note  string
	Icon  *ui.SVG
	Tone  ui.Color // zero falls back to MutedForeground
	Node  func()   // optional custom node rendered inside the 22 DIP rail slot
}

// Timeline renders a chronological vertical timeline with 22 DIP semantic nodes,
// a continuous 1 DIP rail line, aligned title + 12 DIP timestamp header, and an
// optional subtle note block underneath.
func Timeline(c *ui.Context, key any, label string, items []TimelineItem) ui.Element {
	p := theme.Of(c)
	const nodeSize float32 = 22
	return ui.Column(c.Key(key)).Role(ui.RoleList).Label(label).FillWidth().Shrink(0).Children(func() {
		for i, item := range items {
			it := item
			last := i == len(items)-1
			note := strings.TrimSpace(it.Note)
			bottomPad := float32(14)
			if last {
				bottomPad = 0
			}
			rowKey := it.Key
			if rowKey == nil {
				rowKey = i
			}
			tone := it.Tone
			if tone == (ui.Color{}) {
				tone = p.MutedForeground
			}
			ui.Row(c.Key(rowKey)).Role(ui.RoleListItem).FillWidth().Shrink(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("rail")).Width(nodeSize).Shrink(0).AlignItems(ui.Center).Children(func() {
					if it.Node != nil {
						ui.Box(c.Key("node")).Size(nodeSize, nodeSize).Shrink(0).Center().Children(it.Node)
					} else if it.Icon != nil {
						ui.Box(c.Key("node")).Size(nodeSize, nodeSize).Shrink(0).Radius(nodeSize/2).
							Background(p.Secondary).Border(1, p.Border).Center().Children(func() {
							ui.Icon(c, it.Icon).FontSize(12).TextColor(tone)
						})
					} else {
						ui.Box(c.Key("node")).Size(nodeSize, nodeSize).Shrink(0).Center().Children(func() {
							ui.Box(c.Key("dot")).Size(8, 8).Radius(4).Background(tone)
						})
					}
					if !last {
						ui.Box(c.Key("line")).Width(1).Grow(1).Margin(4, 0, 4, 0).Background(p.Border)
					}
				})
				ui.Column(c.Key("content")).Grow(1).Shrink(1).MinWidth(0).Gap(6).Padding(0, 0, bottomPad, 0).Children(func() {
					ui.Row(c.Key("head")).FillWidth().MinHeight(nodeSize).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c.Key("title"), it.Title).FontSize(RowFont).TextColor(p.Foreground).
							SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if it.Time != "" {
							ui.Text(c.Key("time"), it.Time).FontSize(CaptionFont).FontFeatures("tnum").
								TextColor(p.Description()).SingleLine().Shrink(0)
						}
					})
					if note != "" {
						ui.Column(c.Key("note")).FillWidth().Padding(8, 12).Radius(p.Radius).
							Background(p.Foreground.Alpha(0.03)).Border(1, p.Border).Children(func() {
							ui.Text(c.Key("text"), note).FillWidth().FontSize(RowFont).LineHeight(1.55).
								TextColor(p.MutedForeground).Selectable()
						})
					}
				})
			})
		}
	})
}
