package conversation

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func renderComposerTelemetryStrip(c *ui.Context, s *ContextMeterState, source meterSource) {
	type quota struct {
		chip  quotaChipChoice
		shown bool
	}
	primary := ui.NewMemo(func() quota {
		chip, shown := pickPrimaryQuotaChip(collectQuotaMetrics(source.metrics.Get().Lead))
		return quota{chip, shown}
	})
	ui.Row().Key("telemetry-strip").Style(style.Gap(2), style.Align(style.Center), style.Shrink(0)).Children(func() {
		ui.Dynamic(func() {
			if q := primary.Get(); q.shown {
				renderQuotaChip(c, s, q.chip, source)
			}
		})
		if !s.Compact {
			speed := ui.NewMemo(func() float64 {
				d := source.stats.Get()
				if d.RecentSpeed != nil {
					return *d.RecentSpeed
				}
				if d.Speed != nil {
					return *d.Speed
				}
				return 0
			})
			ui.Show(func() bool { return speed.Get() > 0 }, func() { renderTPSChip(c, s, source, speed.Get) })
			turns := ui.NewMemo(func() uint64 {
				if n := source.stats.Get().Turns; n != nil {
					return *n
				}
				return 0
			})
			ui.Show(func() bool { return turns.Get() > 0 }, func() { renderTurnsChip(c, s, source, turns.Get) })
		}
		renderContextRingChip(c, s, source)
	})
}

func quotaToneColor(p *theme.Palette, remPct float64) style.Color {
	switch {
	case remPct <= 5:
		return p.Danger
	case remPct <= 25:
		return p.Warning
	default:
		return p.MutedForeground
	}
}

// One selected chip drives every popover. Native dismissal clears just the
// selection that owned the dismissed layer, not a newly opened sibling.
func meterPopover(c *ui.Context, s *ContextMeterState, anchor ui.Element, id string, content func(ui.Element)) {
	active := s.active
	open := ui.NewSignal(active.Peek() == id)
	selectChip := func(next string) {
		s.ActivePopover = next
		s.Open = next == popoverContext
		active.Set(next)
	}
	ui.Watch(active.Get, func(next, _ string) { open.Set(next == id) })
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown && active.Peek() == id {
			selectChip("")
		}
	})
	anchor.HasPopup(ui.PopupDialog).Style(style.Dynamic(func() style.Attr {
		hover := style.Background(theme.Of(c).Hover)
		if open.Get() {
			return hover
		}
		return style.Hover(hover)
	})).OnClick(func() {
		if active.Peek() == id {
			selectChip("")
		} else {
			selectChip(id)
		}
	})
	kit.Popover(c, anchor, open, func(panel ui.Element) {
		panel.Style(style.Padding(0))
		ui.Dynamic(func() { content(panel) })
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 8})
}

// Keep the panel and switcher mounted while changing the statistics source.
func meterPeerBody(c *ui.Context, s *ContextMeterState, source meterSource, panel ui.Element, body func(meterRead)) {
	peers := ui.NewMemoFunc(func() []ContextMeterPeer {
		return source.stats.Get().Peers
	}, func(a, b []ContextMeterPeer) bool {
		return slices.EqualFunc(a, b, func(x, y ContextMeterPeer) bool {
			return x.ID == y.ID && x.Name == y.Name && x.RoleID == y.RoleID && x.Status == y.Status && x.Primary == y.Primary && x.Avatar == y.Avatar
		})
	}).Get()
	resolvePeerStats(s, source.stats.Peek())
	peer := ui.NewSignal(s.ActivePeer)
	if len(peers) > 1 {
		kit.Snapped(panel)
		renderPeerSwitcher(c, s, peers, peer, source)
		ui.Divider().Key("peer-divider").Style(style.Background(theme.Of(c).Border))
	}
	body(func() *ContextStats {
		peer.Get()
		d := source.stats.Get()
		stats, loading := resolvePeerStats(s, d)
		if stats != nil {
			return stats
		}
		if loading {
			return &ContextStats{}
		}
		return d
	})
}

func renderQuotaChip(c *ui.Context, s *ContextMeterState, chip quotaChipChoice, source meterSource) {
	p := theme.Of(c)
	pctText := chip.balance
	label := chip.Provider
	if pctText == "" {
		pctText = quotaChipPercentLabel(chip.Percent)
		label = chip.Label
	}
	label = strings.TrimSpace(label + " " + pctText)
	b := ui.ButtonBase().Key("quota-chip").Label(label).Style(style.Height(24), style.PaddingX(8), style.Gap(5),
		style.Radius(12), style.Shrink(0), style.Align(style.Center), style.Cursor(style.CursorPointer))
	tip := label
	if chip.balance == "" && chip.Provider != "" {
		win := chip.RowLabel
		if win == "" {
			win = chip.Label
		}
		tip = fmt.Sprintf("%s · %s · %s", chip.Provider, win, percentLabel(chip.Percent))
	}
	kit.Tooltip(c, b, tip)
	b.Children(func() {
		if chip.balance != "" {
			icon := chip.icon
			if icon == nil {
				icon = icons.Gauge
			}
			ui.Icon(icon).Key("ico").Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.Shrink(0))
			ui.Text(chip.balance).Key("balance").Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"),
				style.SingleLine(true), style.MaxWidth(100), style.Ellipsis("…"), style.TextColor(p.MutedForeground))
			return
		}
		kit.Ring(c, chip.Percent, false, quotaRingTone(chip.Percent), "")
		ui.Row().Key("val").Style(style.Gap(2), style.Align(style.Start)).Children(func() {
			ui.Text(pctText).Key("pct").Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true),
				style.TextColor(quotaToneColor(p, chip.Percent)))
			if chip.Label != "" {
				ui.Text(chip.Label).Key("win").Style(style.FontSize(9), style.SingleLine(true), style.Margin(-1, 0, 0, 0), style.TextColor(p.MutedForeground))
			}
		})
	})
	meterPopover(c, s, b, popoverQuota, func(panel ui.Element) {
		metrics := collectQuotaMetrics(source.metrics.Get().Lead)
		panel.Style(style.Width(quotaPopoverWidth(metrics)))
		ui.ScrollView().Key("quota-scroll").Style(style.Width(style.Fill), usageMaxHeight(c), style.Padding(14, 16)).Children(func() { renderQuotaPopoverBody(c, metrics) })
	})
}

func telemetryTileBackground(p *theme.Palette) style.Color {
	if p.Dark {
		return p.Foreground.Alpha(0.06)
	}
	return p.Foreground.Alpha(0.045)
}

func quotaTileValueColor(p *theme.Palette, remPct float64) style.Color {
	switch {
	case remPct <= 5:
		return p.Danger
	case remPct <= 25:
		return p.Warning
	default:
		return p.Foreground
	}
}

func renderQuotaMeterTile(c *ui.Context, key string, row Row, single, showReset bool) ui.Element {
	p := theme.Of(c)
	remPct := math.Max(0, math.Min(100, row.Progress))
	valText := quotaTileValueText(row, remPct)
	tile := ui.Row().Key(key).Style(style.MinWidth(0), style.Radius(10), style.Align(style.Center), style.Background(telemetryTileBackground(p)))
	if single {
		tile.Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10))
	} else {
		tile.Style(style.Grow(1), style.Basis(0), style.Padding(8, 10), style.Gap(9))
	}
	tile.Children(func() {
		kit.RingSized(c, 22, 2.5, remPct, false, quotaRingTone(remPct), row.Label)
		if single {
			ui.Column().Key("meta").Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(row.Label).Key("lbl").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.Foreground))
				if row.Detail != "" {
					ui.Row().Key("rst-row").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
						ui.Icon(icons.Clock).Key("clk").Style(style.FontSize(11), style.Shrink(0), style.TextColor(p.MutedForeground))
						ui.Text(shortResetLabel(row.Detail)).Key("rst").Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"),
							style.SingleLine(true), style.TextColor(p.MutedForeground))
					})
				}
			})
			ui.Text(valText).Key("rem").Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true),
				style.Shrink(0), style.TextColor(quotaTileValueColor(p, remPct)))
			return
		}
		ui.Column().Key("meta").Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Key("top").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(row.Label).Key("lbl").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true),
					style.Ellipsis("…"), style.Grow(1), style.MinWidth(0), style.TextColor(p.Foreground))
				ui.Text(valText).Key("rem").Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"),
					style.SingleLine(true), style.Shrink(0), style.TextColor(quotaTileValueColor(p, remPct)))
			})
			if row.Detail != "" {
				ui.Text(shortResetLabel(row.Detail)).Key("rst").Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"),
					style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.MutedForeground))
			} else if showReset {
				ui.Text("—").Key("rst-none").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground.Alpha(0.6)))
			}
		})
	})
	return tile
}

func renderQuotaPopoverBody(c *ui.Context, metrics []Metric) {
	p := theme.Of(c)
	ui.Column().Key("quota-body").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		for idx, m := range metrics {
			if idx > 0 {
				ui.Divider().Key(fmt.Sprintf("qdiv-%d", idx)).Style(style.Background(p.Border))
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
			ui.Column().Key(fmt.Sprintf("qprov-%d", idx)).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Row().Key("head").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					icon := m.Icon
					if icon == nil {
						icon = icons.Gauge
					}
					ui.Icon(icon).Key("ico").Style(style.FontSize(15), style.Shrink(0), style.TextColor(p.Foreground))
					ui.Text(m.Label).Key("name").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"),
						style.Grow(1), style.MinWidth(0), style.TextColor(p.Foreground))
					if creditRow != nil {
						ui.Row().Key("cred-pill").Style(style.Height(22), style.Padding(0, 8), style.Radius(11), style.Gap(5),
							style.Shrink(0), style.Align(style.Center), style.Background(telemetryTileBackground(p))).Children(func() {
							if creditRow.Label != "" {
								ui.Text(creditRow.Label).Key("clbl").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
							}
							ui.Text(creditRow.Value).Key("cred").Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"),
								style.SingleLine(true), style.TextColor(p.Foreground))
						})
					}
				})
				if len(meters) == 1 {
					renderQuotaMeterTile(c, "m-0", meters[0], true, showReset)
				} else if len(meters) > 1 {
					ui.Column().Key("grid").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
						for r := 0; r < len(meters); r += 2 {
							ui.Row().Key(fmt.Sprintf("row-%d", r)).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
								renderQuotaMeterTile(c, fmt.Sprintf("m-%d", r), meters[r], false, showReset)
								if r+1 < len(meters) {
									renderQuotaMeterTile(c, fmt.Sprintf("m-%d", r+1), meters[r+1], false, showReset)
								}
							})
						}
					})
				}
				if len(extraRows) > 0 {
					ui.Column().Key("extra").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4)).Children(func() {
						for i, row := range extraRows {
							ui.Row().Key(fmt.Sprintf("erow-%d", i)).Style(style.Width(style.Fill), style.MinWidth(0),
								style.Gap(12), style.Align(style.Center)).Children(func() {
								ui.Text(row.Label).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Ellipsis("…"),
									style.Grow(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
								ui.Text(row.Value).Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"), style.SingleLine(true),
									style.Shrink(0), style.TextColor(p.Foreground))
							})
						}
					})
				}
			})
		}
	})
}

func renderTPSChip(c *ui.Context, s *ContextMeterState, source meterSource, chipSpeed func() float64) {
	ink := func() style.Color { return theme.Of(c).MutedForeground }
	text := ui.NewMemo(func() string { return fmt.Sprintf("%.0f %s", chipSpeed(), i18n.T(c, "meter_speed_unit")) })
	b := ui.ButtonBase().Key("tps-chip").Label(func() string { return contextTPSLabel + " " + text.Get() }).Style(style.Height(24), style.PaddingX(7),
		style.Gap(4), style.Radius(12), style.Shrink(0), style.Align(style.Center), style.Cursor(style.CursorPointer))
	b.Children(func() {
		ui.Icon(icons.Gauge).Key("ico").Style(style.FontSize(14), style.TextColor(ink), style.Shrink(0))
		ui.Text(text.Get).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(ink))
	})
	meterPopover(c, s, b, popoverTPS, func(panel ui.Element) {
		panel.Style(style.Width(300))
		meterPeerBody(c, s, source, panel, func(read meterRead) {
			ui.ScrollView().Key("tps-scroll").Style(style.Width(style.Fill), usageMaxHeight(c), style.PaddingX(16)).Children(func() {
				read.section(func(d *ContextStats) ContextStats {
					return ContextStats{
						Speed: d.Speed, RecentSpeed: d.RecentSpeed, AvgSpeed: d.AvgSpeed,
						RecentFirstToken: d.RecentFirstToken, AvgFirstToken: d.AvgFirstToken, FirstToken: d.FirstToken,
					}
				}, func(stats *ContextStats) { renderTPSPopoverBody(c, stats) })
			})
		})
	})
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
	ui.Column().Key("tps-body").Style(style.Width(style.Fill), style.Padding(14, 0), style.Gap(8)).Children(func() {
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
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		for i, tile := range pair {
			ui.Column().Key(fmt.Sprintf("tile-%d", i)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0),
				style.Padding(8, 10), style.Gap(4), style.Radius(10), style.Background(telemetryTileBackground(p))).Children(func() {
				ui.Text(tile[0]).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
				ui.Text(tile[1]).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true))
			})
		}
	})
}

func renderTurnsChip(c *ui.Context, s *ContextMeterState, source meterSource, turns func() uint64) {
	ink := func() style.Color { return theme.Of(c).MutedForeground }
	turnsCount := func() string { return fmt.Sprint(turns()) }
	turnsLabel := ui.NewMemo(func() string { return fmt.Sprintf("%d %s", turns(), i18n.T(c, "composer_turns")) })
	b := ui.ButtonBase().Key("turns-chip").Label(turnsLabel.Get).Style(style.Height(24), style.PaddingX(7),
		style.Gap(4), style.Radius(12), style.Shrink(0), style.Align(style.Center), style.Cursor(style.CursorPointer))
	ui.Dynamic(func() { kit.Tooltip(c, b, turnsLabel.Get()) })
	b.Children(func() {
		ui.Icon(icons.MessagesSquare).Key("ico").Style(style.FontSize(14), style.TextColor(ink), style.Shrink(0))
		ui.Text(turnsCount).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(ink))
	})
	meterPopover(c, s, b, popoverTurns, func(panel ui.Element) {
		panel.Style(style.Width(300))
		meterPeerBody(c, s, source, panel, func(read meterRead) {
			ui.ScrollView().Key("turns-scroll").Style(style.Width(style.Fill), usageMaxHeight(c), style.PaddingX(16)).Children(func() {
				read.section(func(d *ContextStats) ContextStats {
					return ContextStats{
						Turns: d.Turns, RecentTurns: d.RecentTurns, AvgTurns: d.AvgTurns,
						Input: d.Input, Output: d.Output, PartialTokens: d.PartialTokens,
					}
				}, func(stats *ContextStats) { renderTurnsPopoverBody(c, stats) })
			})
		})
	})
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
	// Fixed 2x2 grid matching TPS popover height so switching Bots never jumps vertically.
	ui.Column().Key("turns-body").Style(style.Width(style.Fill), style.Padding(14, 0), style.Gap(8)).Children(func() {
		renderTelemetryTileRow(c, "turns-row-1", [2][2]string{
			{i18n.T(c, "meter_recent_turns"), recentTurns},
			{i18n.T(c, "meter_avg_turns"), avgTurns},
		})
		renderTelemetryTileRow(c, "turns-row-2", [2][2]string{
			{i18n.T(c, "meter_total_turns"), totalTurns},
			{i18n.T(c, "composer_tokens"), d.totalTokens()},
		})
	})
}

func renderPeerSwitcher(c *ui.Context, s *ContextMeterState, peers []ContextMeterPeer, active *ui.Signal[string], source meterSource) {
	p := theme.Of(c)
	btnSize, avSize, gap := peerAvatarMetrics(len(peers), 268)
	ui.Row().Key("peer-switcher").Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(10, 12),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(gap), style.Overflow(style.Clip)).Children(func() {
		for i, peer := range peers {
			selected := func() bool {
				id := active.Get()
				return id == "" && peer.Primary || id != "" && id == peer.ID
			}
			b := ui.ButtonBase().Key(fmt.Sprintf("peer-%d-%s", i, peer.ID)).Label(peer.Name).Style(style.Size(btnSize),
				style.Shrink(0), style.Radius(btnSize/2), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).AccessSelected(selected)
			hover := ui.NewSignal(false)
			b.OnHover(func(on bool) { hover.Set(on) }).Style(style.Hover(style.BorderWidth(2), style.BorderColor(p.Border)),
				style.When(selected, style.BorderWidth(2), style.BorderColor(p.Primary)))
			kit.Tooltip(c, b, peer.Name)
			b.Children(func() {
				roleID := peer.RoleID
				if roleID == "" {
					roleID = peer.ID
				}
				drawn := kit.RoleAvatar(c, roleID, peer.Avatar, avSize)
				drawn.Style(style.When(func() bool { return !selected() && !hover.Get() }, style.Opacity(.55)))
				if peer.Status == "running" || peer.Status == "waiting" || peer.Status == "failed" {
					dotTone := p.Primary
					if peer.Status == "waiting" {
						dotTone = p.Warning
					} else if peer.Status == "failed" {
						dotTone = p.Danger
					}
					ui.Box().Key("st").Style(style.Position(style.Absolute), style.Right(0), style.Bottom(0), style.Size(7),
						style.Radius(4), style.Background(dotTone), style.BorderWidth(1), style.BorderColor(p.Popover))
				}
			}).OnClick(func() {
				if peer.Primary {
					s.ActivePeer = ""
				} else {
					s.ActivePeer = peer.ID
				}
				active.Set(s.ActivePeer)
				for _, current := range source.stats.Peek().Peers {
					if current.ID == peer.ID && current.OnSelect != nil {
						current.OnSelect()
						break
					}
				}
			})
		}
	})
}
