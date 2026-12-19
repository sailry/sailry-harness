//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// MyGo's ui/chart draws axes, lines, bars and pies but no treemap, and
// CrychicUI's chart package is not used: the treemap is drawn here, each
// tile a positioned element so it keeps its tooltip, hover and accessible
// label, and moves to its new place when the values change.

// Treemap draws groups as a squarified treemap over a legend: the groups
// share the area by their totals, each group's items share its part by
// value, and every tile keeps close to square. A tile too small for its
// label shows it in its tooltip.
func Treemap(c *ui.Context, key any, groups []TreemapGroup, o TreemapOptions) ui.Element {
	p := theme.Of(c)
	height := o.Height
	if height <= 0 {
		height = 280
	}
	root := ui.Column(c.Key(key)).FillWidth().Gap(14)
	root.Children(func() {
		plot := ui.Box(c.Key("plot")).FillWidth().Height(height)
		bounds := plot.Bounds()
		if bounds.W <= 0 {
			// The first frame has no width to divide yet.
			c.Invalidate()
		}
		area := ui.Rect{W: bounds.W, H: height}
		totals := make([]float64, len(groups))
		for i, group := range groups {
			for _, item := range group.Items {
				totals[i] += max(0, item.Value)
			}
		}
		plot.Children(func() {
			for i, frame := range squarify(totals, inflate(area, treemapGap/2)) {
				if totals[i] <= 0 {
					continue
				}
				color := p.Series(i)
				values := make([]float64, len(groups[i].Items))
				for j, item := range groups[i].Items {
					values[j] = max(0, item.Value)
				}
				for j, tile := range squarify(values, frame) {
					if values[j] <= 0 {
						continue
					}
					treemapTile(c, groups[i], groups[i].Items[j], inflate(tile, -treemapGap/2), color)
				}
			}
		})
		ui.Row(c.Key("legend")).FillWidth().Wrap().Gap(18).Children(func() {
			for i, group := range groups {
				if totals[i] <= 0 {
					continue
				}
				ui.Row(c.Key("legend-" + group.ID)).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(10, 10).Radius(3).Background(p.Series(i))
					ui.Text(c, group.Label).FontSize(RowFont)
					if group.Detail != "" {
						ui.Text(c, group.Detail).FontSize(RowFont).TextColor(p.MutedForeground)
					}
				})
			}
		})
	})
	return root
}

func treemapTile(c *ui.Context, group TreemapGroup, item TreemapItem, r ui.Rect, color ui.Color) {
	p := theme.Of(c)
	if r.W <= 0 || r.H <= 0 {
		return
	}
	// MyGo keeps a box at least as large as its padding and border. Keep
	// label padding inside the tile so a small tile preserves its gap.
	tile := ui.Column(c.Key("tile-" + group.ID + "/" + item.ID)).Absolute().Clip().Radius(p.Radius)
	x := tile.Animate("x", r.X, treemapDuration)
	y := tile.Animate("y", r.Y, treemapDuration)
	w := tile.Animate("w", r.W, treemapDuration)
	h := tile.Animate("h", r.H, treemapDuration)
	fill := float32(0.14)
	if tile.Hovered() {
		fill = 0.24
	}
	label := item.Label
	if item.Detail != "" {
		label += " · " + item.Detail
	}
	if group.Label != "" {
		label += " · " + group.Label
	}
	tile.Left(x).Top(y).Width(w).Height(h).Border(min(1, w/2, h/2), color.Alpha(0.38)).
		Background(color.Alpha(fill)).Label(label).Tooltip(label)
	tile.Children(func() {
		if r.W < treemapLabelW || r.H < treemapLabelH {
			return
		}
		ui.Column(c).Fill().Padding(10, 12).Gap(2).Children(func() {
			ui.Text(c, item.Label).FontSize(RowFont).TextColor(color).SingleLine()
			if r.H >= treemapDetailH {
				detail := item.Detail
				if group.Label != "" {
					detail = joinDetail(detail, group.Label)
				}
				ui.Text(c, detail).FontSize(CaptionFont).TextColor(color.Alpha(0.72)).SingleLine()
			}
		})
	})
}
