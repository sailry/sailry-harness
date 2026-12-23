package statisticsdesktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPlotHalfHourDrilldown(t *testing.T) {
	start := time.Date(2026, 4, 12, 23, 30, 0, 0, time.UTC).UnixMilli()
	day := protocol.UsagePoint{Metrics: protocol.UsageMetrics{Responses: 500}}
	recent := protocol.UsagePoint{StartMs: start, Metrics: protocol.UsageMetrics{Responses: 3}}
	trend := buildTrend([]protocol.UsagePoint{day}, []protocol.UsagePoint{recent}, "half_hour", 0, plotTestLabel)
	if trend.hasCost || trend.buckets[0].responses != 3 || trend.buckets[0].endMs != start+halfHourMs {
		t.Fatalf("wrong half-hour report: %+v", trend)
	}
	var from, until int64
	tester := uitest.New(func(c *ui.Context) {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Dynamic(func() {
				renderStackedChart(c, trend, plotRequestsMetric, func(a, b int64) { from, until = a, b }, plotTestLabel)
			})
		})
	}, 600, 320, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	defer uitest.CheckSignals(t, tester)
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
		st := &usagePageState{rangeKey: "7d"}
		m := protocol.UsageMetrics{
			Responses: 2, CacheReadResponses: 2,
			Tokens: &protocol.ConversationUsage{Input: 7, CachedInput: 2, Output: 3},
			Cost: &protocol.UsageCost{Responses: 2, UsdMicros: 1_000_000,
				Breakdown: &protocol.UsageCostBreakdown{Input: 250_000, CacheRead: 50_000, Output: 700_000}},
		}
		data := &usageData{totals: m, days: []protocol.UsagePoint{{Metrics: m}}}
		tester := uitest.New(func(c *ui.Context) {
			ui.Dynamic(func() { r.renderCharts(c, st, func() *usageData { return data }, chartLayoutFor(width), tr) })
		}, int(width), 800, 1, "en", uitest.Quiet)
		t.Cleanup(tester.Close)
		defer uitest.CheckSignals(t, tester)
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
			if r.metric.Peek() != i || !tester.HasText("25.0%") || !tester.HasText("5.0%") || !tester.HasText("70.0%") {
				t.Fatalf("width %v: wanted metric %d, got %d, or missing cost shares", width, i, r.metric.Peek())
			}
		}
	}
}
