//go:build mygo1

package statisticsdesktop

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestUsageNavigationAndPricingFailureRecovery(t *testing.T) {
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
	st := h.state
	original := st.query
	summary := &viewapi.UsageSummary{Totals: protocol.UsageMetrics{Responses: 100, Cost: &protocol.UsageCost{Responses: 80, UsdMicros: 14}}}
	publish := func() { emit(viewapi.UsageOverview{Summary: summary, Complete: true}, nil) }
	publish()
	cat := i18n.New(Locales)
	tester := uitest.New(func(c *ui.Context) { i18n.Bind(c, cat); h.render(c) }, 1160, 1000, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	frame := func() { h.drainPending(); h.renderer.publish(); tester.Frame(); tester.Frame() }
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		frame()
	}
	frame()
	st.page = 2
	st.query.Before = &protocol.UsagePosition{Sequence: 1}
	click("View requests")
	if h.renderer.tab.Peek() != 1 || st.query.RequestPricing != "unpriced" || st.page != 1 || st.query.Before != nil || st.data() != nil || tester.HasText("100 total") {
		t.Fatal("pricing drill retained an old page or filter")
	}
	emit(viewapi.UsageOverview{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest})
	frame()
	if !tester.HasText("All") || !tester.HasText("Overview") || st.view == nil || st.view.err == nil || tester.HasText("No usage yet") {
		t.Fatal("unsupported pricing query did not leave recovery controls and an error")
	}
	click("All")
	publish()
	frame()
	if st.query.RequestPricing != "" || !tester.HasText("100 total") {
		t.Fatal("could not recover all requests")
	}
	click("Priced")
	publish()
	frame()
	if st.query.RequestPricing != "priced" || !tester.HasText("80 total") || !tester.HasText("Est. cost  <$0.01") {
		t.Fatal("priced count or micro-dollar cost missing")
	}
	click("Unpriced")
	publish()
	frame()
	if !tester.HasText("20 total") || tester.HasText("Est. cost  <$0.01") {
		t.Fatal("unpriced rows inherited the total cost")
	}
	click("Overview")
	if h.renderer.tab.Peek() != 0 || st.query.RequestPricing != "" || !tester.HasText("Activity heatmap") {
		t.Fatal("overview lost its calendar while loading")
	}
	publish()
	frame()
	h.renderer.openInterval(original.StartMs, original.StartMs+dayMs)
	publish()
	frame()
	if !st.interval || st.advance() || h.renderer.tab.Peek() != 1 || st.query.EndMs != original.StartMs+dayMs {
		t.Fatalf("trend drill did not retain its interval: interval=%t, tab=%d, start=%d, end=%d, want [%d,%d)", st.interval, h.renderer.tab.Peek(), st.query.StartMs, st.query.EndMs, original.StartMs, original.StartMs+dayMs)
	}
	click("Unpriced")
	emit(viewapi.UsageOverview{Error: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}}, nil)
	frame()
	click("Overview")
	if st.interval || st.query.RequestPricing != "" || st.query.StartMs != original.StartMs || st.query.EndMs != original.EndMs {
		t.Fatal("failed drill did not restore the original range")
	}
	publish()
	frame()
	h.renderer.openGroup("model", "model-a")
	frame()
	if h.renderer.tab.Peek() != 1 || st.selectedValue("model") != "model-a" || st.data() != nil {
		t.Fatal("group drill showed an unfiltered report")
	}
	publish()
	frame()
	if !tester.HasText("100 total") {
		t.Fatal("group drill did not load the new report")
	}
}
