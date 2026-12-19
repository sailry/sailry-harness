package statisticsdesktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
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

func (r *usagePageRenderer) renderRequests(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	p := theme.Of(c)
	ui.Row(c.Key("requests-toolbar")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Text(c, t("usage_column_responses")).FontSize(kit.RowFont).TextColor(p.Foreground)
			if data != nil {
				kit.Tag(c, formatGrouped(requestCount(data)))
			}
			if st.interval {
				kit.IconButton(c.Key("clear-interval"), icons.Close, t("usage_clear_interval"), 32, false).OnClick(func() { host.SelectFilter("range", st.rangeKey) })
			}
			if data != nil && data.query.RequestPricing != "unpriced" && pricedCount(data.totals) > 0 {
				ui.Text(c, t("usage_column_cost")+"  "+displayUSD(data.totals.Cost.UsdMicros)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			}
		})
		values := []string{"", "unpriced", "priced"}
		selected := 0
		for i, value := range values {
			if value == st.query.RequestPricing {
				selected = i
			}
		}
		if kit.Segmented(c, "request-pricing", &selected, []string{t("usage_all"), t("usage_unpriced"), t("usage_priced")}, kit.SegmentedProps{}).Label(t("usage_pricing_coverage")).Changed() {
			host.SelectFilter("pricing", values[selected])
		}
	})
	if data == nil || data != st.data() {
		renderUsageStatus(c, host, st, t)
		return
	}
	r.renderRequestTable(c, host, st, data, t)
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

func drawSpark(pt *ui.Painter, rect ui.Rect, samples []protocol.UsagePoint, index int, ink ui.Color) {
	if len(samples) < 2 {
		return
	}
	var peak float32
	for _, s := range samples {
		if v, ok := sparkValue(s.Metrics, index); ok {
			peak = max(peak, v)
		}
	}
	if peak == 0 {
		return
	}
	var path ui.Path
	var down, drawn bool
	for i, s := range samples {
		v, ok := sparkValue(s.Metrics, index)
		if !ok {
			down = false
			continue
		}
		x := rect.X + float32(i)*(rect.W-2)/float32(len(samples)-1) + 1
		y := rect.Y + rect.H - 2 - v/peak*(rect.H-4)
		if down {
			path.LineTo(x, y)
			drawn = true
		} else {
			path.MoveTo(x, y)
		}
		down = true
	}
	if drawn {
		pt.StrokePath(&path, 1.5, ink)
	}
}

func (r *usagePageRenderer) renderSummary(c *ui.Context, host usagePageHost, data *usageData, t translateFunc) {
	p := theme.Of(c)
	ov := r.summaryFor(data)
	unknown := t("composer_metric_unknown")
	labels := [4]string{t("usage_cost"), t("usage_total_tokens"), t("usage_responses"), t("usage_hit_rate")}
	values := [4]string{unknown, unknown, formatGrouped(ov.responses), unknown}
	notes := [4]string{t("usage_cost_priced", "priced", formatGrouped(ov.priced), "responses", formatGrouped(ov.responses)), "", t("usage_speed") + "  " + unknown, t("usage_cache_hits") + "  " + unknown}
	if ov.priced > 0 {
		values[0] = displayUSD(data.totals.Cost.UsdMicros)
	}
	if ov.hasTotal {
		values[1] = formatCompact(ov.total)
		notes[1] = t("usage_output_count", "tokens", formatCompact(ov.parts[2]))
	}
	if ov.reported < ov.responses {
		notes[1] = t("usage_reported", "reported", formatGrouped(ov.reported), "responses", formatGrouped(ov.responses))
	}
	if ov.hasSpeed {
		notes[2] = ov.speed + " " + t("usage_speed_unit")
	}
	if ov.hasHit {
		values[3] = conversation.CacheHitLabel(ov.hit)
		notes[3] = t("usage_cache_hits") + "  " + formatCompact(ov.parts[0])
	}
	colors := [4]ui.Color{p.Chart[0], p.Chart[2], p.Chart[3], p.Success}
	samples := data.days
	if data.query.EndMs-data.query.StartMs <= dayMs {
		samples = data.recent
	}
	cols := 4
	if r.contentWidth < 810 {
		cols = 2
	}
	if r.contentWidth < 420 {
		cols = 1
	}
	for first := 0; first < len(labels); first += cols {
		ui.Row(c.Key(first)).FillWidth().Gap(14).Children(func() {
			for i := first; i < first+cols; i++ {
				if i > first {
					ui.Box(c).Width(1).Height(80).Background(p.Border)
				}
				cell := ui.Column(c.Key(i)).Basis(0).Grow(1).MinWidth(0).Gap(6)
				if i == 1 && ov.hasTotal {
					cell.Tooltip(t("usage_token_coverage", "reported", formatGrouped(ov.reported), "responses", formatGrouped(ov.responses)) + "\n" + formatGrouped(ov.total) + " " + t("usage_column_tokens"))
				}
				cell.Children(func() {
					ui.Text(c, labels[i]).SingleLine().FontSize(kit.RowFont).TextColor(p.MutedForeground)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Justify(ui.SpaceBetween).Children(func() {
						ui.Text(c, values[i]).SingleLine().FontSize(26).TextColor(p.Foreground).Shrink(1).Tooltip(values[i])
						if len(values[i]) <= 8 && r.contentWidth/float32(cols) > 218 {
							ui.Box(c).Width(56).Height(24).Shrink(1).Draw(func(pt *ui.Painter, b ui.Rect) { drawSpark(pt, b, samples, i, colors[i]) })
						}
					})
					ui.Text(c, notes[i]).SingleLine().FontSize(kit.RowFont).TextColor(p.MutedForeground).Tooltip(notes[i])
				})
			}
		})
	}
	if note := pricingNote(data.totals, t); note != "" {
		ui.Box(c).FillWidth().Height(1).Background(p.Border)
		ui.Row(c.Key("pricing-notice")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, note).TextColor(p.Warning).FontSize(kit.RowFont).Shrink(1)
			kit.TextAction(c.Key("view-unpriced"), t("usage_show_unpriced"), host.State().previous != nil).OnClick(func() { host.SelectFilter("pricing", "unpriced"); r.showTab(1) })
		})
	}
}
