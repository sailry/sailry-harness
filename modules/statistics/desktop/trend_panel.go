package statisticsdesktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/kit"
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
		amount = displayUSD(b.cost.total)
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
