//go:build mygo1

package statisticsdesktop

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func renderStackedChart(c *ui.Context, data trendData, metric int, open func(int64, int64), t translateFunc) {
	p := theme.Of(c)
	colors := plotColors(c)
	labels := plotLabels(t, metric == plotCostMetric && data.hasWrites)
	maximum, ticks := data.maximum, data.ticks
	switch metric {
	case plotCostMetric:
		maximum, ticks = data.costMaximum, data.costTicks
	case plotRequestsMetric:
		maximum, ticks = data.requestMaximum, data.requestTicks
	case plotTokensMetric:
		if data.missingCache {
			labels[0] = t("usage_column_input")
		}
	}
	if data.requestMaximum == 0 || metric == plotCostMetric && !data.hasCost {
		message := t("usage_plot_empty")
		if data.requestMaximum > 0 {
			message = t("usage_plot_no_priced")
		}
		ui.Row().Style(style.Width(style.Fill), style.Height(252), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(message).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		})
		return
	}
	scale := chart.NewLinear(0, max(maximum, 1))
	leftTicks := make([]chart.Tick, len(ticks))
	for i, tk := range ticks {
		leftTicks[i] = chart.Tick{At: scale.At(tk.value), Value: tk.value, Label: tk.label}
	}
	bottomTicks := make([]chart.Tick, 0, len(data.buckets))
	for i, b := range data.buckets {
		if b.label != "" && len(data.buckets) > 0 {
			bottomTicks = append(bottomTicks, chart.Tick{
				At:    (float32(i) + 0.5) / float32(len(data.buckets)),
				Label: b.label,
			})
		}
	}

	chart.Plot(chart.Axes{Left: leftTicks, Bottom: bottomTicks}, func(area ui.Element) {
		for _, tk := range leftTicks {
			chart.RuleY(tk.At, 1).Style(style.Background(p.Border))
		}
		if len(data.buckets) == 0 {
			return
		}
		size := area.Size()
		band := float32(1) / float32(len(data.buckets))
		for i, b := range data.buckets {
			middle := (float32(i) + 0.5) * band
			x := chart.Span{Lo: middle - band*0.4, Hi: middle + band*0.4}
			values := b.plotValues(metric)
			total := 0.0
			for s, val := range values {
				if val <= 0 {
					continue
				}
				color := colors[s]
				if metric == plotCostMetric && b.cost.missing {
					color = p.MutedForeground
				}
				chart.Rect(x, scale.Span(total, total+val)).Key(fmt.Sprintf("bar/%d/%d", i, s)).Style(style.Background(color), style.MaxWidth(40), style.Left(func() style.Length {
					w := size.Get().Width
					return style.Percent(100 * (middle - min(band*0.4, 20/max(w, 1))))
				})).IgnoreInput(true)
				total += val
			}
			// One target per interval keeps short, stacked and missing bars usable.
			hit := chart.Rect(chart.Span{Lo: float32(i) * band, Hi: float32(i+1) * band}, chart.Span{Lo: 0, Hi: 1}).Key(b.startMs)
			tip := b.plotTip(metric, t)
			hit.Label(b.heading + " " + tip.Rows[metric].Value)
			if open != nil {
				hit.Role(ui.RoleButton).Focusable().Style(style.Cursor(style.CursorPointer)).OnClick(func() { open(b.startMs, b.endMs) })
				highlight := style.Background(p.MutedForeground.Alpha(0.08))
				hit.Style(style.Hover(highlight), style.Focused(highlight))
			}
			kit.ChartTooltip(c, hit, tip)
		}
	}).Style(style.Height(220), style.Width(style.Fill), style.Gap(8))
	ui.Row().Key("legend").Style(style.Width(style.Fill), style.MinHeight(20), style.Wrap(true), style.Gap(14), style.Align(style.Center)).Children(func() {
		if metric == plotRequestsMetric {
			plotSwatch(c, t("usage_column_responses"), colors[0])
			return
		}
		if metric != plotCostMetric || data.hasBreakdown {
			for i, label := range labels {
				plotSwatch(c, label, colors[i])
			}
		}
		if metric == plotCostMetric && data.missingBreakdown {
			plotSwatch(c, t("usage_plot_unavailable"), p.MutedForeground)
		}
	})
}

func renderHeatmap(c *ui.Context, grid heatmapGrid) ui.Element {
	p := theme.Of(c)
	active := p.Chart[heatmapColorIdx]
	return ui.Column().Style(style.Width(style.Fill), style.MaxWidth(float32(grid.columns)*24)).Children(func() {
		ui.Box().Key("plot").Style(style.Width(style.Fill), style.AspectRatio(float32(grid.columns)/float32(grid.rows))).Children(func() {
			chart.Plot(chart.Axes{}, func(_ ui.Element) {
				for i, cell := range grid.cells {
					color := p.Muted
					if cell.intensity > 0 {
						color = active.Alpha(cell.intensity)
					}
					x := chart.Span{
						Lo: float32(cell.column) / float32(grid.columns),
						Hi: (float32(cell.column) + 0.8) / float32(grid.columns),
					}
					y := chart.Span{
						Lo: 1 - (float32(cell.row)+0.8)/float32(grid.rows),
						Hi: 1 - float32(cell.row)/float32(grid.rows),
					}
					mark := chart.Rect(x, y).Key(i).Style(style.Background(color), style.Radius(2))
					kit.ChartTooltip(c, mark, cell.tip)
				}
			}).Style(style.Width(style.Fill), style.Height(style.Fill))
		})
		ui.Box().Key("months").Style(style.Width(style.Fill), style.Height(24)).Children(func() {
			for i, cell := range grid.cells {
				if cell.label == "" {
					continue
				}
				lbl := ui.Text(cell.label).Key(i).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground), style.Position(style.Absolute), style.Top(4))
				if cell.column == grid.columns-1 {
					lbl.Style(style.Right(0))
				} else {
					lbl.Style(style.Left(style.Percent(100 * float32(cell.column) / float32(grid.columns))))
				}
			}
		})
	})
}
