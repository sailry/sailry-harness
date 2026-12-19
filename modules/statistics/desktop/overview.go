package statisticsdesktop

import (
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Pricing only constrains the request page. The aggregates still cover the entire interval.
func pricedCount(m protocol.UsageMetrics) uint64 {
	if m.Cost == nil {
		return 0
	}
	return min(m.Responses, m.Cost.Responses)
}

func requestCount(data *usageData) uint64 {
	m := data.totals
	switch data.query.RequestPricing {
	case "unpriced":
		return m.Responses - pricedCount(m)
	case "priced":
		return pricedCount(m)
	default:
		return m.Responses
	}
}

func pricingNote(m protocol.UsageMetrics, t translateFunc) string {
	missing := m.Responses - pricedCount(m)
	if missing == 0 {
		return ""
	}
	if m.UnpricedTokens != nil {
		return t("usage_not_included", "count", formatGrouped(missing), "tokens", formatGrouped(*m.UnpricedTokens))
	}
	return t("usage_without_price", "count", formatGrouped(missing))
}

// Each tile follows the same time axis. Missing measurements break the line
// rather than implying a zero cost or cache hit rate.
func sparkValue(m protocol.UsageMetrics, index int) (float32, bool) {
	switch index {
	case 0:
		if pricedCount(m) > 0 {
			return float32(m.Cost.UsdMicros), true
		}
		return 0, m.Responses == 0
	case 1:
		v, ok := pointTotalValue(m)
		return float32(v), ok
	case 2:
		return float32(m.Responses), true
	default:
		if cacheComplete(m) && m.Tokens.Input > 0 {
			return float32(m.Tokens.CachedInput) / float32(m.Tokens.Input), true
		}
		return 0, false
	}
}
