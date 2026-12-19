package statisticsdesktop

import (
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func plotTestLabel(key string, _ ...any) string {
	if key == "composer_metric_unknown" {
		return "—"
	}
	return key
}

func TestPlotWeeklyIntervalsAndIndependentMetrics(t *testing.T) {
	// Sunday and Monday in UTC+05:30 belong to different local weeks.
	start := time.Date(2026, 4, 12, 0, 0, 0, 0, time.FixedZone("", 330*60)).UnixMilli()
	cost := &protocol.UsageCost{UsdMicros: 250_000, Responses: 1, Breakdown: &protocol.UsageCostBreakdown{
		Input: 100_000, CacheRead: 10_000, CacheWrite: 40_000, Output: 100_000,
	}}
	days := []protocol.UsagePoint{
		{StartMs: start, Metrics: protocol.UsageMetrics{Responses: 1, CacheReadResponses: 1, Cost: cost, Tokens: &protocol.ConversationUsage{Input: 10, CachedInput: 3, Output: 2}}},
		{StartMs: start + dayMs, Metrics: protocol.UsageMetrics{Responses: 2, Cost: cost}},
		{StartMs: start + 2*dayMs, Metrics: protocol.UsageMetrics{Responses: 3, Cost: cost}},
	}
	trend := buildTrend(days, nil, "week", 330, plotTestLabel)
	if len(trend.buckets) != 2 || trend.costMaximum != 600_000 || trend.requestMaximum < 5 || !trend.hasWrites {
		t.Fatalf("weekly trend: %+v", trend)
	}
	sunday, week := trend.buckets[0], trend.buckets[1]
	if sunday.startMs != start || sunday.endMs != start+dayMs || week.startMs != sunday.endMs || week.endMs != start+3*dayMs {
		t.Fatalf("incorrect weekly drilldown: %+v", trend.buckets)
	}
	if sunday.plotValues(plotTokensMetric) != [3]float64{7, 3, 2} || week.footerVal != "—" || week.plotValues(plotRequestsMetric) != [3]float64{5} {
		t.Fatalf("token coverage must not suppress requests: %+v", trend.buckets)
	}
	if week.plotValues(plotCostMetric) != [3]float64{200_000, 100_000, 200_000} || week.plotTip(plotCostMetric, plotTestLabel).Rows[0].Value != "$0.50+" {
		t.Fatalf("partial pricing or split lost: %+v", week)
	}
}

func TestPlotNoInventedCostCategories(t *testing.T) {
	for _, breakdown := range []*protocol.UsageCostBreakdown{nil, {Input: 1}, {Input: ^uint64(0), Output: 4}} {
		cost := &protocol.UsageCost{Responses: 1, UsdMicros: 3, Breakdown: breakdown}
		points := []protocol.UsagePoint{{Metrics: protocol.UsageMetrics{Responses: 1, Cost: cost}}}
		trend := buildTrend(points, nil, "day", 0, plotTestLabel)
		if !trend.missingBreakdown || trend.hasBreakdown || trend.buckets[0].cost.parts != [3]uint64{} || trend.buckets[0].cost.total != 3 {
			t.Fatalf("unavailable split was attributed: %+v", trend)
		}
		if len(trend.costTicks) != 2 || trend.costTicks[0].label != "$0.00" || trend.costTicks[1].label != "$0.01" || trend.buckets[0].plotTip(plotCostMetric, plotTestLabel).Rows[0].Value != "<$0.01" {
			t.Fatalf("sub-cent pricing lost: %+v", trend.costTicks)
		}
	}
}
