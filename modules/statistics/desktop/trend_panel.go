package statisticsdesktop

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	plotCostMetric = iota
	plotTokensMetric
	plotRequestsMetric
)

// A total remains usable even when an older peer supplied no breakdown.
// Never allocate that total to categories based on token counts.
type plotCost struct {
	total, priced             uint64
	parts                     [3]uint64 // regular input, cache (reads and writes), output
	known, missing, hasWrites bool
}

func (v *plotCost) add(cost *protocol.UsageCost) {
	if cost == nil {
		return
	}
	v.known = true
	v.total += cost.UsdMicros
	v.priced += cost.Responses
	b := cost.Breakdown
	if b == nil || !plotPartsMatch(cost.UsdMicros, *b) {
		v.missing = true
		return
	}
	v.parts[0] += b.Input
	v.parts[1] += b.CacheRead + b.CacheWrite
	v.parts[2] += b.Output
	v.hasWrites = v.hasWrites || b.CacheWrite > 0
}

func plotPartsMatch(total uint64, b protocol.UsageCostBreakdown) bool {
	// Subtract instead of summing so a malformed split cannot wrap to total.
	for _, amount := range [...]uint64{b.Input, b.Output, b.CacheRead, b.CacheWrite} {
		if amount > total {
			return false
		}
		total -= amount
	}
	return total == 0
}

func plotUSD(micros uint64, precise bool) string {
	if precise {
		v := formatExactUSD(micros)
		return "$" + v[:len(v)-4] + strings.TrimRight(v[len(v)-4:], "0")
	}
	if micros > 0 && micros < 10_000 {
		return "<$0.01"
	}
	return "$" + formatAmountUSD(micros)
}

func plotColors(c *ui.Context) [3]ui.Color {
	p := theme.Of(c)
	return [3]ui.Color{p.Success, p.Chart[1], p.Chart[3]}
}

func (b trendBar) plotValues(metric int) [3]float64 {
	switch metric {
	case plotRequestsMetric:
		return [3]float64{float64(b.responses)}
	case plotCostMetric:
		if b.cost.missing {
			// A single neutral bar shows the known total without implying a split.
			return [3]float64{float64(b.cost.total)}
		}
		return [3]float64{float64(b.cost.parts[0]), float64(b.cost.parts[1]), float64(b.cost.parts[2])}
	default:
		// tokenParts uses cache-first order; the plot stacks input first.
		return [3]float64{b.values[1], b.values[0], b.values[2]}
	}
}

func (b trendBar) plotTip(metric int, t translateFunc) kit.ChartTip {
	amount := t("composer_metric_unknown")
	if b.cost.known {
		amount = plotUSD(b.cost.total, true)
		if b.cost.priced < b.responses {
			amount += "+"
		}
	}
	tip := kit.ChartTip{Heading: b.heading, Rows: []kit.ChartTipRow{
		{Label: t("usage_column_cost"), Value: amount},
		{Label: b.footerLbl, Value: b.footerVal},
		{Label: t("usage_column_responses"), Value: formatGrouped(b.responses)},
	}}
	if metric == plotTokensMetric {
		for _, i := range []int{1, 0, 2} {
			tip.Rows = append(tip.Rows, kit.ChartTipRow{Label: b.rowLabels[i], Value: b.rowValues[i]})
		}
	}
	return tip
}

func plotLabels(t translateFunc, writes bool) [3]string {
	cache := t("usage_plot_cache")
	if writes {
		cache = t("usage_plot_cache_all")
	}
	return [3]string{t("usage_plot_input"), cache, t("usage_column_output")}
}

func (r *usagePageRenderer) renderCharts(c *ui.Context, st *usagePageState, data *usageData, t translateFunc) {
	wide := r.contentWidth >= 840
	cards := ui.Column(c.Key("usage-charts")).FillWidth().Gap(16)
	if wide {
		cards.Row()
	}
	cards.Children(func() {
		left := ui.Column(c.Key("trend-pane")).MinWidth(0)
		if wide {
			left.Basis(0).Grow(1.8)
		}
		left.Children(func() {
			r.renderCard(c, "usage-trend-card", func() {
				ui.Row(c.Key("header")).FillWidth().Wrap().Justify(ui.SpaceBetween).AlignItems(ui.Center).MinHeight(34).Gap(8).Children(func() {
					ui.Text(c, t("usage_trend")).FontSize(kit.RowFont)
					labels := []string{t("usage_column_cost"), t("usage_column_tokens"), t("usage_column_responses")}
					kit.Segmented(c, "usage-trend-metric", &r.metric, labels, kit.SegmentedProps{}).Label(t("usage_trend"))
				})
				unit := rangeUnit(st.rangeKey)
				trend := r.trendFor(data, unit, i18n.Match(c.Locale()), t)
				var open func(int64, int64)
				if st.previous == nil {
					open = r.openInterval
				}
				renderStackedChart(c.Key("trend-"+unit), trend, r.metric, open, t)
			})
		})
		right := ui.Column(c.Key("cost-pane")).MinWidth(0)
		if wide {
			right.Basis(0).Grow(1).MinWidth(306)
		}
		right.Children(func() {
			r.renderCard(c, "usage-cost-card", func() {
				renderCostComposition(c, data.totals, !wide && r.contentWidth >= 520, t)
			})
		})
	})
}

func plotSwatch(c *ui.Context, label string, color ui.Color) {
	ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
		ui.Box(c).Size(9, 9).Radius(3).Background(color)
		ui.Text(c, label).SingleLine().FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground)
	})
}

func renderCostComposition(c *ui.Context, totals protocol.UsageMetrics, horizontal bool, t translateFunc) {
	p := theme.Of(c)
	ui.Row(c.Key("header")).FillWidth().MinHeight(34).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		ui.Text(c, t("usage_plot_composition")).FontSize(kit.RowFont)
		ui.Text(c, "USD").FontSize(kit.RowFont).TextColor(p.MutedForeground)
	})
	var cost plotCost
	cost.add(totals.Cost)
	colors := plotColors(c)
	labels := plotLabels(t, cost.hasWrites)
	unknown := t("composer_metric_unknown")
	amount, caption := unknown, t("usage_plot_unpriced")
	if cost.known {
		amount, caption = plotUSD(cost.total, false), t("usage_column_cost")
		if cost.priced < totals.Responses {
			amount += "+"
		}
	}
	body := ui.Column(c.Key("composition")).FillWidth().AlignItems(ui.Center).Gap(12)
	if horizontal {
		body.Row()
	}
	body.Children(func() {
		ring := ui.Column(c.Key("donut")).Size(144, 144).Center().Label(caption + " " + amount)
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
			ui.Text(c, amount).FontSize(23).MaxWidth(108).SingleLine().FontFeatures("tnum")
			ui.Text(c, caption).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground)
		})
		rows := ui.Column(c.Key("cost-rows")).MinWidth(0)
		if horizontal {
			rows.Basis(0).Grow(1)
		} else {
			rows.FillWidth()
		}
		rows.Children(func() {
			if cost.missing {
				ui.Row(c).FillWidth().Height(96).Center().Children(func() {
					ui.Text(c, t("usage_plot_unavailable")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
				})
				return
			}
			for i, part := range cost.parts {
				value, share := unknown, unknown
				if cost.known {
					value = plotUSD(part, false)
					if percent, ok := formatPercentOneDecimal(ratioPercent(part, cost.total)); ok {
						share = percent
					}
				}
				ui.Row(c.Key(i)).FillWidth().Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
					plotSwatch(c, labels[i], colors[i])
					ui.Box(c).Grow(1)
					ui.Text(c, value).FontSize(kit.RowFont).SingleLine().FontFeatures("tnum")
					ui.Row(c).Width(56).Justify(ui.End).Children(func() {
						ui.Text(c, share).FontSize(kit.RowFont).SingleLine().FontFeatures("tnum").TextColor(p.MutedForeground)
					})
				})
			}
		})
	})
}
