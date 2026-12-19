//go:build mygo1

package statisticsdesktop

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *usagePageRenderer) renderRequests(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	p := theme.Of(c)
	ui.Row().Key("requests-toolbar").Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
			ui.Text(t("usage_column_responses")).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
			if data != nil {
				kit.Tag(c, formatGrouped(requestCount(data)))
			}
			if st.interval {
				kit.IconButton(c, icons.Close, t("usage_clear_interval"), 32, false).Key("clear-interval").OnClick(func() { host.SelectFilter("range", st.rangeKey); r.publish() })
			}
			if data != nil && data.query.RequestPricing != "unpriced" && pricedCount(data.totals) > 0 {
				ui.Text(t("usage_column_cost")+"  "+displayUSD(data.totals.Cost.UsdMicros)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}
		})
		values := []string{"", "unpriced", "priced"}
		selected := 0
		for i, value := range values {
			if value == st.query.RequestPricing {
				selected = i
			}
		}
		choice := ui.NewSignal(selected)
		kit.Segmented(c, "request-pricing", choice, []string{t("usage_all"), t("usage_unpriced"), t("usage_priced")}, kit.SegmentedProps{}).Label(t("usage_pricing_coverage")).OnChange(func() {
			host.SelectFilter("pricing", values[choice.Peek()])
			r.publish()
		})
	})
	if data == nil || data != st.data() {
		renderUsageStatus(c, host, st, t)
		return
	}
	r.renderRequestTable(c, host, st, data, t)
}
func drawSpark(pt *ui.Painter, rect ui.Rect, samples []protocol.UsagePoint, index int, ink style.Color) {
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

func summaryColumns(width float32) int {
	if width < 420 {
		return 1
	}
	if width < 810 {
		return 2
	}
	return 4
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
	colors := [4]style.Color{p.Chart[0], p.Chart[2], p.Chart[3], p.Success}
	samples := data.days
	if data.query.EndMs-data.query.StartMs <= dayMs {
		samples = data.recent
	}
	cols := summaryColumns(r.contentWidth)
	for first := 0; first < len(labels); first += cols {
		ui.Row().Key(first).Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
			for i := first; i < first+cols; i++ {
				if i > first {
					ui.Box().Style(style.Width(1), style.Height(80), style.Background(p.Border))
				}
				cell := ui.Column().Key(i).Style(style.Basis(0), style.Grow(1), style.MinWidth(0), style.Gap(6))
				if i == 1 && ov.hasTotal {
					cell.Tooltip(t("usage_token_coverage", "reported", formatGrouped(ov.reported), "responses", formatGrouped(ov.responses)) + "\n" + formatGrouped(ov.total) + " " + t("usage_column_tokens"))
				}
				cell.Children(func() {
					ui.Text(labels[i]).Style(style.SingleLine(true), style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Justify(style.SpaceBetween)).Children(func() {
						ui.Text(values[i]).Style(style.SingleLine(true), style.FontSize(26), style.TextColor(p.Foreground), style.Shrink(1)).Tooltip(values[i])
						if len(values[i]) <= 8 && r.contentWidth/float32(cols) > 218 {
							ui.Box().Style(style.Width(56), style.Height(24), style.Shrink(1)).Draw(func(pt *ui.Painter, b ui.Rect) { drawSpark(pt, b, samples, i, colors[i]) })
						}
					})
					ui.Text(notes[i]).Style(style.SingleLine(true), style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground)).Tooltip(notes[i])
				})
			}
		})
	}
	if note := pricingNote(data.totals, t); note != "" {
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Border))
		ui.Row().Key("pricing-notice").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(note).Style(style.TextColor(p.Warning), style.FontSize(kit.RowFont), style.Shrink(1))
			kit.TextAction(c, t("usage_show_unpriced"), host.State().previous != nil).Key("view-unpriced").OnClick(func() { host.SelectFilter("pricing", "unpriced"); r.showTab(1) })
		})
	}
}
