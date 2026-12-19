//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Treemap divides the plot between groups, then their items, in proportion
// to their totals. The legend and each tile use the group's series color.
// A live list updates the measured plot in place as values change.
func Treemap[V ui.ListValue[TreemapGroup]](c *ui.Context, key any, source V, o TreemapOptions) ui.Element {
	height := o.Height
	if height <= 0 {
		height = 280
	}
	type series struct {
		groups []TreemapGroup
		totals []float64
	}
	data := ui.NewMemo(func() *series {
		var groups []TreemapGroup
		switch v := any(source).(type) {
		case []TreemapGroup:
			groups = v
		case func() []TreemapGroup:
			groups = v()
		case interface{ Get() []TreemapGroup }:
			groups = v.Get()
		}
		totals := make([]float64, len(groups))
		for i, group := range groups {
			for _, item := range group.Items {
				totals[i] += max(0, item.Value)
			}
		}
		return &series{groups, totals}
	})
	return ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		plot := ui.Box().Key("plot").Style(s.Width(s.Fill), s.Height(height))
		size := plot.Size()
		plot.Children(func() {
			// Follow the measured plot, including the first layout and resizes,
			// without polling or invalidating an unmeasured window.
			ui.Dynamic(func() {
				area := ui.Rect{W: size.Get().Width, H: height}
				if area.W <= 0 {
					return
				}
				d := data.Get()
				for i, frame := range squarify(d.totals, inflate(area, treemapGap/2)) {
					if d.totals[i] <= 0 {
						continue
					}
					group := d.groups[i]
					values := make([]float64, len(group.Items))
					for j, item := range group.Items {
						values[j] = max(0, item.Value)
					}
					for j, tile := range squarify(values, frame) {
						if values[j] > 0 {
							treemapTile(c, key, group, group.Items[j], inflate(tile, -treemapGap/2), theme.Of(c).Series(i))
						}
					}
				}
			})
		})
		ui.Row().Key("legend").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(18)).Children(func() {
			ui.Dynamic(func() {
				d := data.Get()
				for i, group := range d.groups {
					if d.totals[i] <= 0 {
						continue
					}
					ui.Row().Key("legend-"+group.ID).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Size(10), s.Radius(3), s.Background(func() s.Color { return theme.Of(c).Series(i) }))
						ui.Text(group.Label).Style(s.FontSize(RowFont))
						if group.Detail != "" {
							ui.Text(group.Detail).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
						}
					})
				}
			})
		})
	})
}

// Match identifies a tile across plot and data changes, so MyGo can animate
// its position and size while honoring the window's reduced-motion setting.
type treemapMatch struct {
	plot        any
	group, item string
}

func treemapTile(c *ui.Context, key any, group TreemapGroup, item TreemapItem, r ui.Rect, color s.Color) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	label := item.Label
	if item.Detail != "" {
		label = joinDetail(label, item.Detail)
	}
	if group.Label != "" {
		label = joinDetail(label, group.Label)
	}
	motion := &ui.Transition{Animation: ui.Animation{Duration: treemapDuration}, Position: true, Size: true,
		Match: treemapMatch{key, group.ID, item.ID}}
	// Keep padding inside the tile and cap its border, so neither can
	// enlarge a small tile into the gap next to it.
	tile := ui.Column().Key("tile-"+group.ID+"/"+item.ID).Label(label).Tooltip(label).Style(
		s.Position(s.Absolute), s.Overflow(s.Clip), s.Radius(theme.Of(c).Radius), s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H),
		s.BorderWidth(min(1, r.W/2, r.H/2)), s.BorderColor(color.Alpha(0.38)), s.Background(color.Alpha(0.14)),
		s.Hover(s.Background(color.Alpha(0.24))), ui.Animate(motion))
	if r.W < treemapLabelW || r.H < treemapLabelH {
		return
	}
	tile.Children(func() {
		ui.Column().Style(s.Size(s.Fill), s.Padding(10, 12), s.Gap(2)).Children(func() {
			ui.Text(item.Label).Style(s.FontSize(RowFont), s.TextColor(color), s.SingleLine(true))
			if r.H >= treemapDetailH {
				detail := item.Detail
				if group.Label != "" {
					detail = joinDetail(detail, group.Label)
				}
				ui.Text(detail).Style(s.FontSize(CaptionFont), s.TextColor(color.Alpha(0.72)), s.SingleLine(true))
			}
		})
	})
}
