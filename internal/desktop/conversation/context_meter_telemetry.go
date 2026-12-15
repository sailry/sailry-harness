package conversation

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const (
	popoverQuota   = "quota"
	popoverTPS     = "tps"
	popoverTurns   = "turns"
	popoverContext = "context"
)

type quotaChipChoice struct {
	Provider string
	RowLabel string
	Label    string
	Percent  float64
	balance  string
	icon     *ui.SVG
	tier     int
	primary  bool
}

func renderComposerTelemetryStrip(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	// Keep s.Open and persistent popover flags synchronized with s.ActivePopover.
	if s.Open && s.ActivePopover != popoverContext {
		s.ActivePopover = popoverContext
		s.quotaOpen, s.tpsOpen, s.turnsOpen = false, false, false
	} else if !s.Open && s.ActivePopover == popoverContext {
		s.ActivePopover = ""
	}
	var metrics MetricSet
	if s.Metrics != nil {
		metrics = s.Metrics(c)
	}
	quotaMetrics := collectQuotaMetrics(metrics.Lead)
	quotaChip, hasQuota := pickPrimaryQuotaChip(quotaMetrics)
	chipSpeed := d.RecentSpeed
	if chipSpeed == nil {
		chipSpeed = d.Speed
	}
	hasTPS := !s.Compact && chipSpeed != nil && *chipSpeed > 0
	hasTurns := !s.Compact && d.Turns != nil && *d.Turns > 0

	if !hasQuota && !hasTPS && !hasTurns {
		renderContextRingChip(c, s, d)
		return
	}
	ui.Row(c.Key("telemetry-strip")).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
		if hasQuota {
			renderQuotaChip(c, s, quotaChip, quotaMetrics)
		}
		if hasTPS {
			renderTPSChip(c, s, d, *chipSpeed)
		}
		if hasTurns {
			renderTurnsChip(c, s, d)
		}
		// Context ring stays pinned at the far right for effortless hover inspection.
		renderContextRingChip(c, s, d)
	})
}

// A provider can report an absolute balance with no known capacity.
// Keep simple footer values without account details in the context summary.
func hasQuotaDetails(m Metric) bool {
	for _, row := range m.Rows {
		if row.Meter || (row.Key != "reset" && strings.TrimSpace(row.Value) != "" && strings.TrimSpace(m.Value) != "") {
			return true
		}
	}
	return false
}

func collectQuotaMetrics(lead []Metric) []Metric {
	var out []Metric
	for _, m := range lead {
		if hasQuotaDetails(m) {
			out = append(out, m)
		}
	}
	return out
}

// pickPrimaryQuotaChip picks ONE single quota window for the bottom bar across
// all team providers/pools: the window with the highest usage (i.e. lowest
// remaining percentage), breaking ties by primary provider then shorter window
// (5h -> 7d -> 30d).
func pickPrimaryQuotaChip(metrics []Metric) (quotaChipChoice, bool) {
	if len(metrics) == 0 {
		return quotaChipChoice{}, false
	}
	var best quotaChipChoice
	found := false
	for _, m := range metrics {
		for _, r := range m.Rows {
			if !r.Meter {
				continue
			}
			short, tier := classifyQuotaRow(r)
			cand := quotaChipChoice{
				Provider: strings.TrimSpace(m.Label),
				RowLabel: strings.TrimSpace(r.Label),
				Label:    short,
				Percent:  math.Max(0, math.Min(100, r.Progress)),
				tier:     tier,
				primary:  m.Primary,
			}
			if !found || isMoreUrgentQuota(cand, best) {
				best = cand
				found = true
			}
		}
	}
	if !found {
		// Amounts from different providers cannot be compared. Prefer the
		// selected provider, keeping the declared order for ties.
		for _, m := range metrics {
			if (found && !m.Primary) || !hasQuotaDetails(m) {
				continue
			}
			best = quotaChipChoice{Provider: m.Label, balance: m.Value, icon: m.Icon}
			found = true
			if m.Primary {
				break
			}
		}
	}
	return best, found
}

// isMoreUrgentQuota orders by lowest remaining percentage first (most used),
// breaking ties by primary provider and then shorter window tier (5h -> 7d).
func isMoreUrgentQuota(a, b quotaChipChoice) bool {
	if math.Abs(a.Percent-b.Percent) > 0.05 {
		return a.Percent < b.Percent
	}
	if a.primary != b.primary {
		return a.primary
	}
	return a.tier < b.tier
}

func classifyQuotaRow(r Row) (shortLabel string, tier int) {
	k := strings.ToLower(r.Key)
	l := strings.ToLower(strings.TrimSpace(r.Label))
	switch {
	case strings.Contains(k, "five_hour") || l == "5h" || strings.HasSuffix(l, " 5h"):
		return "5h", 1
	case strings.Contains(k, "seven_day") || l == "7d" || strings.HasSuffix(l, " 7d"):
		return "7d", 2
	case strings.Contains(k, "monthly") || strings.Contains(k, "thirty_day") || strings.Contains(l, "30"):
		return "30d", 3
	default:
		lbl := strings.TrimSpace(r.Label)
		if lbl == "" {
			lbl = "quota"
		}
		return lbl, 4
	}
}

func quotaChipPercentLabel(pct float64) string {
	return fmt.Sprintf("%.0f%%", math.Round(math.Max(0, math.Min(100, pct))))
}

func quotaToneColor(p *theme.Palette, remPct float64) ui.Color {
	switch {
	case remPct <= 5:
		return p.Danger
	case remPct <= 25:
		return p.Warning
	default:
		return p.MutedForeground
	}
}

func toggleChipPopover(s *ContextMeterState, id string) {
	opening := s.ActivePopover != id
	s.Open = false
	s.quotaOpen, s.tpsOpen, s.turnsOpen = false, false, false
	if !opening {
		s.ActivePopover = ""
		return
	}
	s.ActivePopover = id
	switch id {
	case popoverQuota:
		s.quotaOpen = true
	case popoverTPS:
		s.tpsOpen = true
	case popoverTurns:
		s.turnsOpen = true
	}
}

func quotaRingTone(remPct float64) kit.Tone {
	switch {
	case remPct <= 5:
		return kit.Negative
	case remPct <= 25:
		return kit.Caution
	default:
		return kit.Positive
	}
}

func shortResetLabel(detail string) string {
	// Trim leading "YYYY-" when formatted as "YYYY-MM-DD HH:MM" to keep popover rows compact.
	if len(detail) == 16 && detail[4] == '-' && detail[7] == '-' && detail[10] == ' ' {
		return detail[5:]
	}
	return detail
}

func renderQuotaChip(c *ui.Context, s *ContextMeterState, chip quotaChipChoice, metrics []Metric) {
	p := theme.Of(c)
	s.quotaOpen = s.ActivePopover == popoverQuota
	pctText := chip.balance
	label := chip.Provider
	if pctText == "" {
		pctText = quotaChipPercentLabel(chip.Percent)
		label = chip.Label
	}
	label = strings.TrimSpace(label + " " + pctText)
	b := ui.ButtonBase(c.Key("quota-chip")).Label(label).Height(24).PaddingX(8).Gap(5).Radius(12).Shrink(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if b.Hovered() || s.quotaOpen {
		b.Background(p.Hover)
	}
	tip := label
	if chip.balance == "" && chip.Provider != "" {
		win := chip.RowLabel
		if win == "" {
			win = chip.Label
		}
		tip = fmt.Sprintf("%s · %s · %s", chip.Provider, win, percentLabel(chip.Percent))
	}
	kit.Tooltip(c, b, tip)
	b.HasPopup(ui.PopupDialog).Expanded(s.quotaOpen).Children(func() {
		if chip.balance != "" {
			icon := chip.icon
			if icon == nil {
				icon = icons.Gauge
			}
			ui.Icon(c.Key("ico"), icon).FontSize(kit.RowFont).TextColor(p.MutedForeground).Shrink(0)
			ui.Text(c.Key("balance"), chip.balance).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().MaxWidth(100).Ellipsis("…").TextColor(p.MutedForeground)
			return
		}
		kit.Ring(c, chip.Percent, false, quotaRingTone(chip.Percent), "")
		ui.Row(c.Key("val")).Gap(2).AlignItems(ui.Start).Children(func() {
			ui.Text(c.Key("pct"), pctText).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().TextColor(quotaToneColor(p, chip.Percent))
			if chip.Label != "" {
				ui.Text(c.Key("win"), chip.Label).FontSize(9).SingleLine().Margin(-1, 0, 0, 0).TextColor(p.MutedForeground)
			}
		})
	}).OnClick(func() {
		toggleChipPopover(s, popoverQuota)
	})
	panel := kit.Popover(c, b, &s.quotaOpen, func() {
		_, window := c.Size()
		ui.Scroll(c.Key("quota-scroll")).FillWidth().MaxHeight(min(usagePanelHeight, max(window-usagePanelRoom, usagePanelLeast))).
			Padding(14, 16).Children(func() {
			renderQuotaPopoverBody(c, metrics)
		})
	})
	if !s.quotaOpen && s.ActivePopover == popoverQuota {
		s.ActivePopover = ""
	}
	if panel != (ui.Element{}) {
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(0).Width(quotaPopoverWidth(metrics))
	}
}

func quotaPopoverWidth(metrics []Metric) float32 {
	for _, m := range metrics {
		meters := 0
		for _, r := range m.Rows {
			if r.Meter {
				meters++
			}
		}
		if meters > 1 {
			return 428
		}
	}
	return 356
}

func telemetryTileBackground(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Foreground.Alpha(0.06)
	}
	return p.Foreground.Alpha(0.045)
}

func quotaTileValueColor(p *theme.Palette, remPct float64) ui.Color {
	switch {
	case remPct <= 5:
		return p.Danger
	case remPct <= 25:
		return p.Warning
	default:
		return p.Foreground
	}
}

func formatQuotaPercent(remPct float64) string {
	clamped := math.Max(0, math.Min(100, remPct))
	rounded := math.Round(clamped*10) / 10
	if rounded == math.Trunc(rounded) {
		return fmt.Sprintf("%.0f%%", rounded)
	}
	return fmt.Sprintf("%.1f%%", rounded)
}

func quotaTileValueText(row Row, remPct float64) string {
	if v := strings.TrimSpace(row.Value); v != "" {
		return v
	}
	return formatQuotaPercent(remPct)
}

func renderQuotaMeterTile(c *ui.Context, key string, row Row, single, showReset bool) ui.Element {
	p := theme.Of(c)
	remPct := math.Max(0, math.Min(100, row.Progress))
	valText := quotaTileValueText(row, remPct)
	tile := ui.Row(c.Key(key)).MinWidth(0).Radius(10).AlignItems(ui.Center).
		Background(telemetryTileBackground(p))
	if single {
		tile.FillWidth().Padding(10, 12).Gap(10)
	} else {
		tile.Grow(1).Basis(0).Padding(8, 10).Gap(9)
	}
	tile.Children(func() {
		kit.RingSized(c, 22, 2.5, remPct, false, quotaRingTone(remPct), row.Label)
		if single {
			ui.Column(c.Key("meta")).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c.Key("lbl"), row.Label).FontSize(kit.CaptionFont).SingleLine().Ellipsis("…").TextColor(p.Foreground)
				if row.Detail != "" {
					ui.Row(c.Key("rst-row")).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Icon(c.Key("clk"), icons.Clock).FontSize(11).Shrink(0).TextColor(p.MutedForeground)
						ui.Text(c.Key("rst"), shortResetLabel(row.Detail)).FontSize(kit.CaptionFont).FontFeatures("tnum").SingleLine().TextColor(p.MutedForeground)
					})
				}
			})
			ui.Text(c.Key("rem"), valText).FontSize(kit.RowFont).FontFeatures("tnum").
				SingleLine().Shrink(0).TextColor(quotaTileValueColor(p, remPct))
			return
		}
		ui.Column(c.Key("meta")).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c.Key("top")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c.Key("lbl"), row.Label).FontSize(kit.CaptionFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).TextColor(p.Foreground)
				ui.Text(c.Key("rem"), valText).FontSize(kit.CaptionFont).FontFeatures("tnum").
					SingleLine().Shrink(0).TextColor(quotaTileValueColor(p, remPct))
			})
			if row.Detail != "" {
				ui.Text(c.Key("rst"), shortResetLabel(row.Detail)).FontSize(kit.CaptionFont).FontFeatures("tnum").SingleLine().Ellipsis("…").TextColor(p.MutedForeground)
			} else if showReset {
				ui.Text(c.Key("rst-none"), "—").FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground.Alpha(0.6))
			}
		})
	})
	return tile
}

func renderQuotaPopoverBody(c *ui.Context, metrics []Metric) {
	p := theme.Of(c)
	ui.Column(c.Key("quota-body")).FillWidth().Gap(12).Children(func() {
		for idx, m := range metrics {
			if idx > 0 {
				ui.Divider(c.Key(fmt.Sprintf("qdiv-%d", idx))).Background(p.Border)
			}
			var creditRow *Row
			var extraRows []Row
			var meters []Row
			showReset := false
			for i := range m.Rows {
				row := m.Rows[i]
				if row.Meter {
					meters = append(meters, row)
					if row.Detail != "" {
						showReset = true
					}
				} else if row.Key != "reset" && row.Value != "" {
					if creditRow == nil {
						r := row
						creditRow = &r
					} else {
						extraRows = append(extraRows, row)
					}
				}
			}
			ui.Column(c.Key(fmt.Sprintf("qprov-%d", idx))).FillWidth().Gap(8).Children(func() {
				ui.Row(c.Key("head")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					icon := m.Icon
					if icon == nil {
						icon = icons.Gauge
					}
					ui.Icon(c.Key("ico"), icon).FontSize(15).Shrink(0).TextColor(p.Foreground)
					ui.Text(c.Key("name"), m.Label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).TextColor(p.Foreground)
					if creditRow != nil {
						ui.Row(c.Key("cred-pill")).Height(22).Padding(0, 8).Radius(11).Gap(5).Shrink(0).AlignItems(ui.Center).
							Background(telemetryTileBackground(p)).Children(func() {
							if creditRow.Label != "" {
								ui.Text(c.Key("clbl"), creditRow.Label).FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground)
							}
							ui.Text(c.Key("cred"), creditRow.Value).FontSize(kit.CaptionFont).FontFeatures("tnum").SingleLine().TextColor(p.Foreground)
						})
					}
				})
				if len(meters) == 1 {
					renderQuotaMeterTile(c, "m-0", meters[0], true, showReset)
				} else if len(meters) > 1 {
					ui.Column(c.Key("grid")).FillWidth().MinWidth(0).Gap(8).Children(func() {
						for r := 0; r < len(meters); r += 2 {
							ui.Row(c.Key(fmt.Sprintf("row-%d", r))).FillWidth().MinWidth(0).Gap(8).Children(func() {
								renderQuotaMeterTile(c, fmt.Sprintf("m-%d", r), meters[r], false, showReset)
								if r+1 < len(meters) {
									renderQuotaMeterTile(c, fmt.Sprintf("m-%d", r+1), meters[r+1], false, showReset)
								}
							})
						}
					})
				}
				if len(extraRows) > 0 {
					ui.Column(c.Key("extra")).FillWidth().MinWidth(0).Gap(4).Children(func() {
						for i, row := range extraRows {
							ui.Row(c.Key(fmt.Sprintf("erow-%d", i))).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
								ui.Text(c, row.Label).FontSize(kit.CaptionFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).TextColor(p.MutedForeground)
								ui.Text(c, row.Value).FontSize(kit.CaptionFont).FontFeatures("tnum").SingleLine().Shrink(0).TextColor(p.Foreground)
							})
						}
					})
				}
			})
		}
	})
}

func renderTPSChip(c *ui.Context, s *ContextMeterState, d *ContextStats, chipSpeed float64) {
	p := theme.Of(c)
	s.tpsOpen = s.ActivePopover == popoverTPS
	unit := i18n.T(c, "meter_speed_unit")
	text := fmt.Sprintf("%.0f %s", chipSpeed, unit)
	b := ui.ButtonBase(c.Key("tps-chip")).Label(contextTPSLabel + " " + text).Height(24).PaddingX(7).Gap(4).Radius(12).Shrink(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if b.Hovered() || s.tpsOpen {
		b.Background(p.Hover)
	}
	b.HasPopup(ui.PopupDialog).Expanded(s.tpsOpen).Children(func() {
		ui.Icon(c.Key("ico"), icons.Gauge).FontSize(14).TextColor(p.MutedForeground).Shrink(0)
		ui.Text(c, text).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().TextColor(p.MutedForeground)
	}).OnClick(func() {
		toggleChipPopover(s, popoverTPS)
	})
	panel := kit.Popover(c, b, &s.tpsOpen, func() {
		if len(d.Peers) > 1 {
			renderPeerSwitcher(c, s, d.Peers)
			ui.Divider(c.Key("tps-peer-divider")).Background(p.Border)
		}
		activeStats, loading := resolvePeerStats(s, d)
		if activeStats == nil {
			if loading {
				activeStats = &ContextStats{}
			} else {
				activeStats = d
			}
		}
		_, window := c.Size()
		ui.Scroll(c.Key("tps-scroll")).FillWidth().MaxHeight(min(usagePanelHeight, max(window-usagePanelRoom, usagePanelLeast))).
			PaddingX(16).Children(func() {
			renderTPSPopoverBody(c, activeStats)
		})
	})
	if !s.tpsOpen && s.ActivePopover == popoverTPS {
		s.ActivePopover = ""
	}
	if panel != (ui.Element{}) {
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(0).Width(300)
		if len(d.Peers) > 1 {
			kit.Snapped(panel)
		}
	}
}

func renderTPSPopoverBody(c *ui.Context, d *ContextStats) {
	unit := i18n.T(c, "meter_speed_unit")
	recentSp, avgSp := contextUnknown, contextUnknown
	if d.RecentSpeed != nil {
		recentSp = fmt.Sprintf("%.1f %s", *d.RecentSpeed, unit)
	} else if d.Speed != nil {
		recentSp = fmt.Sprintf("%.1f %s", *d.Speed, unit)
	}
	if d.AvgSpeed != nil {
		avgSp = fmt.Sprintf("%.1f %s", *d.AvgSpeed, unit)
	} else if d.Speed != nil {
		avgSp = fmt.Sprintf("%.1f %s", *d.Speed, unit)
	}
	recentTTFT, avgTTFT := contextUnknown, contextUnknown
	if d.RecentFirstToken != nil {
		recentTTFT = contextDuration(c, *d.RecentFirstToken)
	} else if d.FirstToken != nil {
		recentTTFT = contextDuration(c, *d.FirstToken)
	}
	if d.AvgFirstToken != nil {
		avgTTFT = contextDuration(c, *d.AvgFirstToken)
	} else if d.FirstToken != nil {
		avgTTFT = contextDuration(c, *d.FirstToken)
	}
	ui.Column(c.Key("tps-body")).FillWidth().Padding(14, 0).Gap(8).Children(func() {
		renderTelemetryTileRow(c, "tps-row", [2][2]string{
			{i18n.T(c, "meter_recent_tps"), recentSp},
			{i18n.T(c, "meter_avg_tps"), avgSp},
		})
		renderTelemetryTileRow(c, "ttft-row", [2][2]string{
			{i18n.T(c, "meter_recent_ttft"), recentTTFT},
			{i18n.T(c, "meter_avg_ttft"), avgTTFT},
		})
	})
}

func renderTelemetryTileRow(c *ui.Context, key string, pair [2][2]string) {
	p := theme.Of(c)
	ui.Row(c.Key(key)).FillWidth().Gap(8).Children(func() {
		for i, tile := range pair {
			ui.Column(c.Key(fmt.Sprintf("tile-%d", i))).Grow(1).Basis(0).MinWidth(0).Padding(8, 10).Gap(4).Radius(10).
				Background(telemetryTileBackground(p)).Children(func() {
				ui.Text(c, tile[0]).FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground)
				ui.Text(c, tile[1]).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine()
			})
		}
	})
}

func renderTurnsChip(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	p := theme.Of(c)
	s.turnsOpen = s.ActivePopover == popoverTurns
	turnsCount := fmt.Sprintf("%d", *d.Turns)
	turnsLabel := fmt.Sprintf("%d %s", *d.Turns, i18n.T(c, "composer_turns"))
	b := ui.ButtonBase(c.Key("turns-chip")).Label(turnsLabel).Height(24).PaddingX(7).Gap(4).Radius(12).Shrink(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if b.Hovered() || s.turnsOpen {
		b.Background(p.Hover)
	}
	kit.Tooltip(c, b, turnsLabel)
	b.HasPopup(ui.PopupDialog).Expanded(s.turnsOpen).Children(func() {
		ui.Icon(c.Key("ico"), icons.MessagesSquare).FontSize(14).TextColor(p.MutedForeground).Shrink(0)
		ui.Text(c, turnsCount).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().TextColor(p.MutedForeground)
	}).OnClick(func() {
		toggleChipPopover(s, popoverTurns)
	})
	panel := kit.Popover(c, b, &s.turnsOpen, func() {
		if len(d.Peers) > 1 {
			renderPeerSwitcher(c, s, d.Peers)
			ui.Divider(c.Key("turns-peer-divider")).Background(p.Border)
		}
		activeStats, loading := resolvePeerStats(s, d)
		if activeStats == nil {
			if loading {
				activeStats = &ContextStats{}
			} else {
				activeStats = d
			}
		}
		_, window := c.Size()
		ui.Scroll(c.Key("turns-scroll")).FillWidth().MaxHeight(min(usagePanelHeight, max(window-usagePanelRoom, usagePanelLeast))).
			PaddingX(16).Children(func() {
			renderTurnsPopoverBody(c, activeStats)
		})
	})
	if !s.turnsOpen && s.ActivePopover == popoverTurns {
		s.ActivePopover = ""
	}
	if panel != (ui.Element{}) {
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(0).Width(300)
		if len(d.Peers) > 1 {
			kit.Snapped(panel)
		}
	}
}

func formatAvgTurns(v float64) string {
	if math.Abs(v-math.Round(v)) < 0.05 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	return fmt.Sprintf("%.1f", v)
}

func renderTurnsPopoverBody(c *ui.Context, d *ContextStats) {
	totalTurns, recentTurns, avgTurns := contextUnknown, contextUnknown, contextUnknown
	if d.Turns != nil {
		totalTurns = fmt.Sprint(*d.Turns)
	}
	if d.RecentTurns != nil {
		recentTurns = fmt.Sprint(*d.RecentTurns)
	} else if d.Turns != nil {
		recentTurns = totalTurns
	}
	if d.AvgTurns != nil {
		avgTurns = formatAvgTurns(*d.AvgTurns)
	} else if d.Turns != nil {
		avgTurns = totalTurns
	}
	totalTokens := contextUnknown
	if d.Input != nil || d.Output != nil {
		var n uint64
		if d.Input != nil {
			n += *d.Input
		}
		if d.Output != nil {
			n += *d.Output
		}
		totalTokens = Count(int(n))
	}
	// Fixed 2x2 grid matching TPS popover height so switching Bots never jumps vertically.
	ui.Column(c.Key("turns-body")).FillWidth().Padding(14, 0).Gap(8).Children(func() {
		renderTelemetryTileRow(c, "turns-row-1", [2][2]string{
			{i18n.T(c, "meter_recent_turns"), recentTurns},
			{i18n.T(c, "meter_avg_turns"), avgTurns},
		})
		renderTelemetryTileRow(c, "turns-row-2", [2][2]string{
			{i18n.T(c, "meter_total_turns"), totalTurns},
			{i18n.T(c, "composer_tokens"), totalTokens},
		})
	})
}

func resolvePeerStats(s *ContextMeterState, d *ContextStats) (*ContextStats, bool) {
	if len(d.Peers) == 0 {
		return d, false
	}
	if s.ActivePeer != "" {
		for _, peer := range d.Peers {
			if peer.ID == s.ActivePeer {
				if peer.Stats != nil {
					return peer.Stats, peer.Loading
				}
				return nil, peer.Loading
			}
		}
		s.ActivePeer = ""
	}
	for _, peer := range d.Peers {
		if peer.Primary && peer.Stats != nil {
			return peer.Stats, peer.Loading
		}
	}
	return d, false
}

func peerAvatarMetrics(count int, maxWidth float32) (btnSize, avSize, gap float32) {
	if count <= 5 {
		return 34, 28, 6
	}
	gap = 4
	if count >= 8 {
		gap = 2
	}
	avail := maxWidth - float32(count-1)*gap
	btnSize = min(float32(34), max(float32(18), avail/float32(count)))
	inset := float32(6)
	if btnSize < 26 {
		inset = 4
	}
	avSize = max(float32(14), btnSize-inset)
	return btnSize, avSize, gap
}

func renderPeerSwitcher(c *ui.Context, s *ContextMeterState, peers []ContextMeterPeer) {
	p := theme.Of(c)
	btnSize, avSize, gap := peerAvatarMetrics(len(peers), 268)
	ui.Row(c.Key("peer-switcher")).FillWidth().MinWidth(0).Padding(10, 12).Center().Gap(gap).AlignItems(ui.Center).Clip().Children(func() {
		for i, peer := range peers {
			peerCopy := peer
			selected := (s.ActivePeer == "" && peerCopy.Primary) || (s.ActivePeer != "" && s.ActivePeer == peerCopy.ID)
			b := ui.ButtonBase(c.Key(fmt.Sprintf("peer-%d-%s", i, peerCopy.ID))).Label(peerCopy.Name).
				Size(btnSize, btnSize).Shrink(0).Radius(btnSize / 2).Center().Cursor(ui.CursorPointer).AccessSelected(selected)
			if selected {
				b.Border(2, p.Primary)
			} else if b.Hovered() {
				b.Border(2, p.Border)
			}
			kit.Tooltip(c, b, peerCopy.Name)
			b.Children(func() {
				roleID := peerCopy.RoleID
				if roleID == "" {
					roleID = peerCopy.ID
				}
				drawn := kit.RoleAvatar(c, roleID, peerCopy.Avatar, avSize)
				if !selected && !b.Hovered() {
					drawn.Opacity(0.55)
				}
				if peerCopy.Status == "running" || peerCopy.Status == "waiting" || peerCopy.Status == "failed" {
					dotTone := p.Primary
					if peerCopy.Status == "waiting" {
						dotTone = p.Warning
					} else if peerCopy.Status == "failed" {
						dotTone = p.Danger
					}
					ui.Box(c.Key("st")).Absolute().Right(0).Bottom(0).Size(7, 7).Radius(4).Background(dotTone).Border(1, p.Popover)
				}
			}).OnClick(func() {
				if peerCopy.Primary {
					s.ActivePeer = ""
				} else {
					s.ActivePeer = peerCopy.ID
				}
				if peerCopy.OnSelect != nil {
					peerCopy.OnSelect()
				}
			})
		}
	})
}
