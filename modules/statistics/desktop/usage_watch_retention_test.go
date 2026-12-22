package statisticsdesktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestUsageWatchRetainsCardsAndAnnualCalendar(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC) }
	var emit func(viewapi.UsageOverview, error)
	svc := &viewapi.UsageServices{WatchOverview: func(_ context.Context, _ protocol.NodeID, _ protocol.UsageQuery, update func(viewapi.UsageOverview, error)) (viewapi.UsageWatch, error) {
		emit = update
		return viewapi.UsageWatch{}, nil
	}}
	h := newLiveUsageController(shell.WindowContext{}, viewapi.Services{Usage: svc}, now)
	defer h.Close()
	h.active = true
	h.observe()
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) { i18n.Bind(c, cat); h.render(c) }, 1160, 1000, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	publish := func(count uint64, refreshing bool) {
		// Each delivery owns fresh pointers, even for identical measurements.
		emit(viewapi.UsageOverview{
			Sources:  []viewapi.UsageNodeSource{{View: viewapi.UsageNodeView{Connected: true, Refreshing: refreshing}}},
			Summary:  &viewapi.UsageSummary{Totals: protocol.UsageMetrics{Responses: count, Cost: &protocol.UsageCost{Responses: 80, UsdMicros: 14}}},
			Complete: true,
		}, nil)
		h.drainPending()
		h.renderer.publish()
		tt.Frame()
		tt.Frame()
	}
	publish(100, false)
	if !tt.HasText("Activity heatmap") || !tt.HasText("100") {
		t.Fatal("overview did not mount")
	}
	before := len(tt.Remakes())
	for i := range 8 {
		tt.Advance(60 * time.Millisecond)
		refreshing := i%4 < 2
		publish(100, refreshing)
		if h.Refreshing() != refreshing {
			t.Fatal("refresh status did not follow the watch")
		}
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "statistics/desktop/") {
			t.Fatalf("unchanged report replaced a card: %+v", rec)
		}
	}

	before = len(tt.Remakes())
	for i := range 8 {
		tt.Advance(60 * time.Millisecond)
		h.SelectFilter("range", []string{"7d", "30d"}[i%2])
		publish(200, false)
		if !tt.HasText(usageWindow(h.state.query)) || !tt.HasText("200") {
			t.Fatal("range or measurement did not update")
		}
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "statistics/desktop/") && rec.Made >= annualHeatmapDays {
			t.Fatalf("range change replaced the annual calendar: %+v", rec)
		}
	}

	q := h.state.annualHeatmapQuery()
	point := protocol.UsagePoint{StartMs: q.EndMs - dayMs, Metrics: protocol.UsageMetrics{Tokens: &protocol.ConversationUsage{Input: 20}}}
	h.heat = newAnnualHeatmapCache(q, "1", []protocol.UsagePoint{point})
	publish(200, false)
	if cells := h.renderer.heatCache.value.cells; len(cells) != annualHeatmapDays || cells[len(cells)-1].intensity != 1 {
		t.Fatal("new annual data did not update the calendar")
	}
}
