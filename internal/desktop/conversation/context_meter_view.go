package conversation

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Signals are scoped to a mounted strip. The public state also survives a remount.
type meterPopovers struct {
	active *ui.Signal[string]
}

// ContextMeter is the composer's usage at the end of its context bar: a
// ring and the share of the window used. It opens a summary of the window,
// the session's pace and the usage figures, with session details on demand.
// The ring is muted until compaction is near.
func ContextMeter(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	if d == nil {
		return
	}
	if s.Open {
		s.ActivePopover = popoverContext
	} else if s.ActivePopover == popoverContext {
		s.ActivePopover = ""
	}
	s.active = ui.NewSignal(s.ActivePopover)
	ui.Dynamic(func() {
		if s.Simple {
			renderSimpleContextMeter(c, s, d)
			return
		}
		renderComposerTelemetryStrip(c, s, d)
	})
}

func renderSimpleContextMeter(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	key, tone := d.State()
	if tone == kit.Info {
		tone = kit.Neutral
	}
	pct := d.percent()
	hint := i18n.T(c, "meter_title") + " · " + i18n.T(c, key)
	if pct >= 0 && !d.Compacting {
		hint = i18n.T(c, "meter_title") + " · " + strings.ReplaceAll(i18n.T(c, "meter_used_percent"), "%{value}", percentLabel(pct))
	}
	if s.SimpleFooter != nil {
		hint = i18n.T(c, "meter_title")
	}
	b := ui.ButtonBase().Key("context-meter").Label(hint).Style(style.Size(32), style.Radius(16), style.Shrink(0),
		style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer))
	kit.Tooltip(c, b, hint)
	b.Children(func() {
		kit.Ring(c, max(pct, 0), d.Compacting, tone, "")
	})
	var quotaMetrics []Metric
	if s.Metrics != nil {
		quotaMetrics = collectQuotaMetrics(s.Metrics(c).Lead)
	}
	width := float32(320)
	if s.SimpleFooter != nil {
		width = 280
	} else if len(quotaMetrics) > 0 {
		width = max(width, quotaPopoverWidth(quotaMetrics))
	}
	meterPopover(c, s, b, popoverContext, func(panel ui.Element) {
		panel.Style(style.Width(width))
		meterPeerBody(c, s, d, panel, func(viewStats *ContextStats) {
			ui.ScrollView().Key("simple-scroll").Style(style.Width(style.Fill), usageMaxHeight(c), style.Padding(14, 16)).Children(func() { renderSimpleContextBody(c, viewStats, quotaMetrics, s.SimpleFooter) })
		})
	})
}

func renderSimpleContextBody(c *ui.Context, d *ContextStats, quotaMetrics []Metric, simpleFooter func(*ui.Context)) {
	p := theme.Of(c)
	key, _ := d.State()
	percent := d.percent()
	tokens := d.totalTokens()
	cost := strings.TrimSpace(d.Cost)
	if cost == "" {
		cost = contextUnknown
	}
	speed := contextUnknown
	if d.RecentSpeed != nil && *d.RecentSpeed > 0 {
		speed = fmt.Sprintf("%.0f/s", *d.RecentSpeed)
	} else if d.Speed != nil && *d.Speed > 0 {
		speed = fmt.Sprintf("%.0f/s", *d.Speed)
	}
	first := contextUnknown
	if d.RecentFirstToken != nil {
		first = contextDuration(c, *d.RecentFirstToken)
	} else if d.FirstToken != nil {
		first = contextDuration(c, *d.FirstToken)
	}
	turns := contextUnknown
	if d.Turns != nil {
		turns = fmt.Sprint(*d.Turns)
	}

	ui.Column().Key("simple-body").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		ui.Column().Key("window").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Row().Key("share").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				share := i18n.T(c, key)
				if percent >= 0 && !d.Compacting {
					share = strings.ReplaceAll(i18n.T(c, "meter_used_percent"), "%{value}", percentLabel(percent))
				}
				ui.Text(share).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				ui.Text(tokenLabel(d.Tokens, d.Estimated)+" / "+contextBoundLabel(d.Limit)).Style(style.FontSize(kit.RowFont),
					style.FontFeatures("tnum"), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
			})
			ui.ProgressBar(max(percent, 0)/100).Key("bar").Style(style.Width(style.Fill), style.Height(4)).Label(i18n.T(c, "meter_title"))
			var notes []string
			if d.Threshold > 0 {
				notes = append(notes, strings.ReplaceAll(i18n.T(c, "meter_compact_at"), "%{value}", contextBoundLabel(d.Threshold)))
			}
			if d.Compactions > 0 {
				notes = append(notes, strings.ReplaceAll(i18n.T(c, "meter_compactions"), "%{count}", fmt.Sprint(d.Compactions)))
			}
			if len(notes) > 0 {
				ui.Text(strings.Join(notes, " · ")).Key("notes").Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
			}
		})

		if simpleFooter != nil {
			ui.Divider().Key("simple-footer-div").Style(style.Background(p.Border))
			simpleFooter(c)
			return
		}

		ui.Column().Key("stats").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			renderTelemetryTileRow(c, "usage-row", [2][2]string{
				{i18n.T(c, "composer_tokens"), tokens},
				{i18n.T(c, "meter_cost"), cost},
			})
			ui.Row().Key("pace-row").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				for i, tile := range [3][2]string{
					{i18n.T(c, "meter_speed"), speed},
					{i18n.T(c, "meter_first_output"), first},
					{i18n.T(c, "composer_turns"), turns},
				} {
					ui.Column().Key(fmt.Sprintf("pace-%d", i)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0),
						style.Padding(8, 10), style.Gap(4), style.Radius(10), style.Background(telemetryTileBackground(p))).Children(func() {
						ui.Text(tile[0]).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
						ui.Text(tile[1]).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true))
					})
				}
			})
		})

		contextCache(c, d)
		if len(quotaMetrics) > 0 {
			ui.Divider().Key("quota-div").Style(style.Background(p.Border))
			renderQuotaPopoverBody(c, quotaMetrics)
		}
	})
}

func renderContextRingChip(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	key, tone := d.State()
	if tone == kit.Info {
		tone = kit.Neutral
	}
	hint := i18n.T(c, "meter_title") + " · " + i18n.T(c, key)
	percent := max(d.percent(), 0)
	b := ui.ButtonBase().Key("context-meter").Label(hint).Style(style.Height(24), style.PaddingX(8),
		style.Gap(6), style.Radius(12), style.Shrink(0), style.Align(style.Center), style.Cursor(style.CursorPointer))
	kit.Tooltip(c, b, hint)
	b.Children(func() {
		kit.Ring(c, percent, d.Compacting, tone, "")
		if d.percent() >= 0 {
			ui.Text(percentLabel(d.percent())).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"),
				style.SingleLine(true), style.TextColor(theme.Of(c).MutedForeground))
		}
	})
	meterPopover(c, s, b, popoverContext, func(panel ui.Element) {
		expanded := ui.NewSignal(s.Expanded)
		panel.Style(style.Width(func() float32 {
			if expanded.Get() {
				return 360
			}
			return 320
		}))
		meterPeerBody(c, s, d, panel, func(viewStats *ContextStats) {
			ui.Dynamic(func() {
				if expanded.Get() {
					contextFull(c, s, viewStats)
					return
				}
				ui.ScrollView().Key("summary-scroll").Style(style.Width(style.Fill), usageMaxHeight(c), style.PaddingX(16)).Children(func() { contextSummary(c, s, viewStats) })
			})
		})
		contextToggle(c, s, expanded)
	})
}

// contextSummary is the meter's card: the window's share used over its bar
// with the compaction line and the cache's hit rate, the session's pace in
// four tiles, then the usage figures (ContextMeterState.Metrics).
func contextSummary(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	p := theme.Of(c)
	key, _ := d.State()
	percent := d.percent()
	ui.Column().Key("summary").Style(style.Width(style.Fill), style.Padding(14, 0), style.Gap(12)).Children(func() {
		ui.Column().Key("window").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Row().Key("share").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				share := i18n.T(c, key)
				if percent >= 0 && !d.Compacting {
					share = strings.ReplaceAll(i18n.T(c, "meter_used_percent"), "%{value}", percentLabel(percent))
				}
				ui.Text(share).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				ui.Text(tokenLabel(d.Tokens, d.Estimated)+" / "+contextBoundLabel(d.Limit)).Style(style.FontSize(kit.RowFont),
					style.FontFeatures("tnum"), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
			})
			ui.ProgressBar(max(percent, 0)/100).Key("bar").Style(style.Width(style.Fill), style.Height(4)).Label(i18n.T(c, "meter_title"))
			rate, hasRate := CacheHitRate(d.CurrentInput, d.CurrentCached)
			if d.Threshold > 0 || hasRate {
				ui.Row().Key("notes").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Justify(style.SpaceBetween)).Children(func() {
					if d.Threshold > 0 {
						ui.Text(i18n.T(c, "meter_compact_at", "value", contextBoundLabel(d.Threshold))).Style(style.FontSize(kit.RowFont),
							style.TextColor(p.MutedForeground))
					}
					if hasRate {
						ui.Text(i18n.T(c, "meter_request_cache")+" "+CacheHitLabel(rate)).Style(style.FontSize(kit.RowFont),
							style.FontFeatures("tnum"), style.TextColor(p.MutedForeground))
					}
				})
			}
		})
		contextPace(c, d)
		if s.Metrics != nil {
			meterFigures(c, s.Metrics(c))
		}
	})
}

// contextPace is the session's pace in a 2×2 grid: the last first token,
// the output speed, the turns and the tokens.
func contextPace(c *ui.Context, d *ContextStats) {
	p := theme.Of(c)
	first, speed, turns := contextUnknown, contextUnknown, contextUnknown
	if d.FirstToken != nil {
		first = contextDuration(c, *d.FirstToken)
	}
	if d.Speed != nil {
		speed = fmt.Sprintf("%.0f/s", *d.Speed)
	}
	if d.Turns != nil {
		turns = fmt.Sprint(*d.Turns)
	}
	tokenLabel := i18n.T(c, "meter_session_tokens")
	if d.RunCount > 1 {
		tokenLabel = i18n.T(c, "meter_bot_tokens")
	}
	tiles := [4][2]string{
		{i18n.T(c, "meter_first_response"), first}, {contextTPSLabel, speed},
		{i18n.T(c, "composer_turns"), turns}, {tokenLabel, d.totalTokens()},
	}
	ui.Column().Key("pace").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		for row := 0; row < 4; row += 2 {
			ui.Row().Key(row).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				for _, tile := range tiles[row : row+2] {
					ui.Column().Key(tile[0]).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(8, 10),
						style.Gap(4), style.Radius(10), style.Background(telemetryTileBackground(p))).Children(func() {
						ui.Text(tile[0]).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
						ui.Text(tile[1]).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true))
					})
				}
			})
		}
	})
}

// meterFigures are the non-quota usage figures under the pace (plan quotas now
// live exclusively in the dedicated bottom-bar quota chip and popover).
func meterFigures(c *ui.Context, set MetricSet) {
	p := theme.Of(c)
	var plain [][]Metric
	var lead []Metric
	for _, m := range set.Lead {
		if !hasQuotaDetails(m) {
			lead = append(lead, m)
		}
	}
	if len(lead) > 0 {
		plain = append(plain, lead)
	}
	for _, group := range set.Groups {
		if len(group) > 0 {
			plain = append(plain, group)
		}
	}
	for i, group := range plain {
		if i > 0 {
			ui.Divider().Key(fmt.Sprint("figures-divider/", i)).Style(style.Background(p.Border))
		}
		ui.Column().Key(fmt.Sprint("figures/", i)).Style(style.Width(style.Fill)).Children(func() {
			for _, m := range group {
				ui.Row().Key(m.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Height(26), style.Gap(8), style.Align(style.Center)).Children(func() {
					if m.Icon != nil {
						ui.Icon(m.Icon).Style(style.FontSize(14), style.Shrink(0), style.TextColor(p.MutedForeground))
					}
					ui.Text(m.Label).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(p.MutedForeground))
					ui.Text(m.Value).Style(style.FontSize(kit.RowFont), style.Shrink(0), style.FontFeatures("tnum"), style.SingleLine(true))
				})
			}
		})
	}
}

// contextToggle is the popover's last row: Show details under the summary,
// Show less under the details.
func contextToggle(c *ui.Context, s *ContextMeterState, expanded *ui.Signal[bool]) {
	p := theme.Of(c)
	label := func() string {
		if expanded.Get() {
			return i18n.T(c, "meter_hide_details")
		}
		return i18n.T(c, "meter_show_details")
	}
	ui.Divider().Key("toggle-divider").Style(style.Background(p.Border))
	ui.ButtonBase().Key("details").Label(label).Expanded(expanded.Get).Style(style.Width(style.Fill),
		style.Height(36), style.PaddingX(16), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.TextColor(p.MutedForeground), style.Hover(style.TextColor(p.Foreground))).OnClick(func() {
		s.Expanded = !expanded.Peek()
		expanded.Set(s.Expanded)
	}).Children(func() {
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.Grow(1), style.SingleLine(true))
		ui.Icon(func() *ui.SVG {
			if expanded.Get() {
				return icons.ChevronUp
			}
			return icons.ChevronDown
		}).Style(style.FontSize(14))
	})
}

// chartColor is a ContextPart's or ContextPhase's color: a chart color by its
// index from 1, the muted text color for -1.
func chartColor(p *theme.Palette, i int) style.Color {
	if i < 1 || i > theme.ChartColors {
		return p.MutedForeground
	}
	return p.Chart[i-1]
}
