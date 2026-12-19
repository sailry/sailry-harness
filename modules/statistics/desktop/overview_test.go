package statisticsdesktop

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPricingCoverageAndRequestCounts(t *testing.T) {
	tr := testT(t, "en")
	d := &usageData{totals: protocol.UsageMetrics{Responses: 100, Cost: &protocol.UsageCost{Responses: 80}}, requests: protocol.UsagePage{HasMore: true}}
	for filter, want := range map[string]uint64{"": 100, "priced": 80, "unpriced": 20} {
		d.query.RequestPricing = filter
		if got := requestCount(d); got != want {
			t.Fatalf("filter %q: got %d, want %d", filter, got, want)
		}
	}
	if got := pricingNote(d.totals, tr); got != "20 unpriced requests excluded from the estimate" {
		t.Fatalf("unknown unpriced tokens: %q", got)
	}
	d.totals.UnpricedTokens = u64(12500)
	if got := pricingNote(d.totals, tr); got != "20 unpriced requests (12,500 tokens) excluded from the estimate" {
		t.Fatalf("known unpriced tokens: %q", got)
	}
	d.totals.Cost.Responses = 100
	if got := pricingNote(d.totals, tr); got != "" {
		t.Fatalf("zero-cost requests are priced: %q", got)
	}
}
