package statisticsdesktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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

func TestPlotHalfHourDrilldown(t *testing.T) {
	start := time.Date(2026, 4, 12, 23, 30, 0, 0, time.UTC).UnixMilli()
	day := protocol.UsagePoint{Metrics: protocol.UsageMetrics{Responses: 500}}
	recent := protocol.UsagePoint{StartMs: start, Metrics: protocol.UsageMetrics{Responses: 3}}
	trend := buildTrend([]protocol.UsagePoint{day}, []protocol.UsagePoint{recent}, "half_hour", 0, plotTestLabel)
	if trend.hasCost || trend.buckets[0].responses != 3 || trend.buckets[0].endMs != start+halfHourMs {
		t.Fatalf("wrong half-hour report: %+v", trend)
	}
	var from, until int64
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			renderStackedChart(c, trend, plotRequestsMetric, func(a, b int64) { from, until = a, b }, plotTestLabel)
		})
	}, 600, 320)
	tester.Frame()
	tester.Frame()
	if err := tester.Click("2026-04-12 23:30–00:00 3"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if from != start || until != start+halfHourMs {
		t.Fatalf("clicked interval = [%d,%d)", from, until)
	}
}

func TestPlotMetricSwitchAndResponsiveComposition(t *testing.T) {
	tr := testT(t, "en")
	for _, width := range []float32{1040, 720, 400} {
		r := newUsagePageRenderer()
		r.contentWidth = width
		st := &usagePageState{rangeKey: "7d"}
		m := protocol.UsageMetrics{
			Responses: 2, CacheReadResponses: 2,
			Tokens: &protocol.ConversationUsage{Input: 7, CachedInput: 2, Output: 3},
			Cost: &protocol.UsageCost{Responses: 2, UsdMicros: 1_000_000,
				Breakdown: &protocol.UsageCostBreakdown{Input: 250_000, CacheRead: 50_000, Output: 700_000}},
		}
		data := &usageData{totals: m, days: []protocol.UsagePoint{{Metrics: m}}}
		tester := ui.NewTester(func(c *ui.Context) {
			r.renderCharts(c, st, data, tr)
		}, int(width), 800)
		tester.Frame()
		tester.Frame()
		left, leftOK := tester.Find(tr("usage_trend"))
		right, rightOK := tester.Find(tr("usage_plot_composition"))
		if !leftOK || !rightOK || (width >= 840 && right.X < left.X+400) || (width < 840 && right.Y < left.Y+250) {
			t.Fatalf("width %v: unexpected chart headers: left=%+v right=%+v", width, left, right)
		}
		for i, key := range []string{"usage_column_cost", "usage_column_tokens", "usage_column_responses"} {
			if i > 0 {
				if err := tester.Click(tr(key)); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			if r.metric != i || !tester.HasText("25.0%") || !tester.HasText("5.0%") || !tester.HasText("70.0%") {
				t.Fatalf("width %v: wanted metric %d, got %d, or missing cost shares", width, i, r.metric)
			}
		}
	}
}
