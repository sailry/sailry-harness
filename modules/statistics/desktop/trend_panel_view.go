package statisticsdesktop

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func plotColors(c *ui.Context) [3]style.Color {
	p := theme.Of(c)
	return [3]style.Color{p.Success, p.Chart[1], p.Chart[3]}
}

type chartLayout struct {
	wide, horizontal bool
}

func chartLayoutFor(width float32) chartLayout {
	return chartLayout{wide: width >= 840, horizontal: width >= 520 && width < 840}
}

func (r *usagePageRenderer) renderCharts(c *ui.Context, st *usagePageState, data func() *usageData, layout chartLayout, t translateFunc) {
	wide := layout.wide
	cards := ui.Column().Key("usage-charts").Style(style.Width(style.Fill), style.Gap(16))
	if wide {
		cards.Style(style.Direction(style.Horizontal))
	}
	cards.Children(func() {
		left := ui.Column().Key("trend-pane").Style(style.MinWidth(0))
		if wide {
			left.Style(style.Basis(0), style.Grow(1.8))
		}
		left.Children(func() {
			r.renderCard(c, "usage-trend-card", func() {
				ui.Row().Key("header").Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.SpaceBetween), style.Align(style.Center), style.MinHeight(34), style.Gap(8)).Children(func() {
					ui.Text(t("usage_trend")).Style(style.FontSize(kit.RowFont))
					labels := []string{t("usage_column_cost"), t("usage_column_tokens"), t("usage_column_responses")}
					kit.Segmented(c, "usage-trend-metric", r.metric, labels, kit.SegmentedProps{}).Label(t("usage_trend"))
				})
				type chartKey struct {
					data     *usageData
					unit     string
					previous bool
				}
				source := ui.NewMemo(func() chartKey {
					r.revision.Get()
					return chartKey{data(), rangeUnit(st.rangeKey), st.previous != nil}
				})
				ui.Dynamic(func() {
					k := source.Get()
					if k.data == nil {
						return
					}
					trend := r.trendFor(k.data, k.unit, i18n.Match(c.Locale()), t)
					var open func(int64, int64)
					if !k.previous {
						open = r.openInterval
					}
					renderStackedChart(c, trend, r.metric.Get(), open, t)
				})
			})
		})
		right := ui.Column().Key("cost-pane").Style(style.MinWidth(0))
		if wide {
			right.Style(style.Basis(0), style.Grow(1), style.MinWidth(306))
		}
		right.Children(func() {
			r.renderCard(c, "usage-cost-card", func() {
				type composition struct {
					cost    plotCost
					partial bool
				}
				totals := ui.NewMemo(func() composition {
					var v composition
					if d := data(); d != nil {
						v.cost.add(d.totals.Cost)
						v.partial = v.cost.known && v.cost.priced < d.totals.Responses
					}
					return v
				})
				ui.Dynamic(func() {
					value := totals.Get()
					renderCostComposition(c, value.cost, value.partial, layout.horizontal, t)
				})
			})
		})
	})
}

func plotSwatch(c *ui.Context, label string, color style.Color) {
	ui.Row().Style(style.Align(style.Center), style.Gap(7)).Children(func() {
		ui.Box().Style(style.Size(9, 9), style.Radius(3), style.Background(color))
		ui.Text(label).Style(style.SingleLine(true), style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
	})
}

func renderCostComposition(c *ui.Context, cost plotCost, partial, horizontal bool, t translateFunc) {
	p := theme.Of(c)
	ui.Row().Key("header").Style(style.Width(style.Fill), style.MinHeight(34), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
		ui.Text(t("usage_plot_composition")).Style(style.FontSize(kit.RowFont))
		ui.Text("USD").Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
	})
	colors := plotColors(c)
	labels := plotLabels(t, cost.hasWrites)
	unknown := t("composer_metric_unknown")
	amount, caption := unknown, t("usage_plot_unpriced")
	if cost.known {
		amount, caption = displayUSD(cost.total), t("usage_column_cost")
		if partial {
			amount += "+"
		}
	}
	body := ui.Column().Key("composition").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12))
	if horizontal {
		body.Style(style.Direction(style.Horizontal))
	}
	body.Children(func() {
		ring := ui.Column().Key("donut").Style(style.Size(144, 144), style.Align(style.Center), style.Justify(style.Center)).Label(caption + " " + amount)
		ring.Draw(func(painter *ui.Painter, rect ui.Rect) {
			cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
			if !cost.known || cost.missing || cost.total == 0 {
				painter.FillPath(chart.Sector(cx, cy, 58, 72, chart.Slice{End: 2 * math.Pi}), p.Border)
				return
			}
			values := []float64{float64(cost.parts[0]), float64(cost.parts[1]), float64(cost.parts[2])}
			for i, slice := range chart.Pie(values, 0) {
				if values[i] > 0 {
					painter.FillPath(chart.Sector(cx, cy, 58, 72, slice), colors[i])
				}
			}
		})
		ring.Children(func() {
			ui.Text(amount).Style(style.FontSize(23), style.MaxWidth(108), style.SingleLine(true), style.FontFeatures("tnum"))
			ui.Text(caption).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
		})
		rows := ui.Column().Key("cost-rows").Style(style.MinWidth(0))
		if horizontal {
			rows.Style(style.Basis(0), style.Grow(1))
		} else {
			rows.Style(style.Width(style.Fill))
		}
		rows.Children(func() {
			if cost.missing {
				ui.Row().Style(style.Width(style.Fill), style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(t("usage_plot_unavailable")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
				})
				return
			}
			for i, part := range cost.parts {
				value, share := unknown, unknown
				if cost.known {
					value = displayUSD(part)
					if percent, ok := formatPercentOneDecimal(ratioPercent(part, cost.total)); ok {
						share = percent
					}
				}
				ui.Row().Key(i).Style(style.Width(style.Fill), style.Height(32), style.Align(style.Center), style.Gap(8)).Children(func() {
					plotSwatch(c, labels[i], colors[i])
					ui.Box().Style(style.Grow(1))
					ui.Text(value).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.FontFeatures("tnum"))
					ui.Row().Style(style.Width(56), style.Justify(style.End)).Children(func() {
						ui.Text(share).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.FontFeatures("tnum"), style.TextColor(p.MutedForeground))
					})
				})
			}
		})
	})
}
