//go:build !mygo1

package statisticsdesktop

import (
	"fmt"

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
		ui.Row(c).FillWidth().Height(252).Center().Children(func() {
			ui.Text(c, message).FontSize(kit.RowFont).TextColor(p.MutedForeground)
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

	chart.Plot(c, chart.Axes{Left: leftTicks, Bottom: bottomTicks}, func(area ui.Element) {
		for _, tk := range leftTicks {
			chart.RuleY(c, tk.At, 1).Background(p.Border)
		}
		if len(data.buckets) == 0 {
			return
		}
		width := area.Bounds().W
		band := float32(1) / float32(len(data.buckets))
		barW := band * 0.8
		if width > 0 {
			barW = min(barW, 40/width)
		}
		for i, b := range data.buckets {
			middle := (float32(i) + 0.5) * band
			x := chart.Span{Lo: middle - barW/2, Hi: middle + barW/2}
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
				chart.Rect(c.Key(fmt.Sprintf("bar/%d/%d", i, s)), x, scale.Span(total, total+val)).Background(color).IgnoreInput(true)
				total += val
			}
			// One target per interval keeps short, stacked and missing bars usable.
			hit := chart.Rect(c.Key(b.startMs), chart.Span{Lo: float32(i) * band, Hi: float32(i+1) * band}, chart.Span{Lo: 0, Hi: 1})
			tip := b.plotTip(metric, t)
			hit.Label(b.heading + " " + tip.Rows[metric].Value)
			if open != nil {
				hit.Role(ui.RoleButton).Focusable().Cursor(ui.CursorPointer).OnClick(func() { open(b.startMs, b.endMs) })
				if hit.Hovered() || hit.Focused() {
					hit.Background(p.MutedForeground.Alpha(0.08))
				}
			}
			kit.ChartTooltip(c, hit, tip)
		}
	}).Height(220).FillWidth().Gap(8)
	ui.Row(c.Key("legend")).FillWidth().MinHeight(20).Wrap().Gap(14).AlignItems(ui.Center).Children(func() {
		if metric == plotRequestsMetric {
			plotSwatch(c, t("usage_column_responses"), colors[0])
			return
		}
		if metric != plotCostMetric || data.hasBreakdown {
			for i, label := range labels {
				plotSwatch(c.Key(i), label, colors[i])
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
	return ui.Column(c).FillWidth().MaxWidth(float32(grid.columns) * 24).Children(func() {
		ui.Box(c.Key("plot")).FillWidth().AspectRatio(float32(grid.columns) / float32(grid.rows)).Children(func() {
			chart.Plot(c, chart.Axes{}, func(_ ui.Element) {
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
					mark := chart.Rect(c.Key(i), x, y).Background(color).Radius(2)
					kit.ChartTooltip(c, mark, cell.tip)
				}
			}).Fill()
		})
		ui.Box(c.Key("months")).FillWidth().Height(24).Children(func() {
			for i, cell := range grid.cells {
				if cell.label == "" {
					continue
				}
				lbl := ui.Text(c.Key(i), cell.label).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground).Absolute().Top(4)
				if cell.column == grid.columns-1 {
					lbl.Right(0)
				} else {
					lbl.LeftPercent(100 * float32(cell.column) / float32(grid.columns))
				}
			}
		})
	})
}
