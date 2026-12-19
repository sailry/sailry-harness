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

// ContextStats is what a session's context meter shows: the window's
// occupancy, the session's usage, its time and its connection. A nil amount
// is unmeasured. Durations are in microseconds.
type ContextStats struct {
	Model string
	// Tokens is the context used, estimated where no request reported it.
	Tokens    *uint64
	Estimated bool
	// Limit is the model's window, Threshold the size that starts automatic
	// compaction and Reserve the room kept for output; 0 where unknown.
	Limit, Threshold, Reserve uint64
	Compacting                bool
	Compactions               uint64
	// Steps are each turn's latest request, oldest first; Parts the context
	// categories summed over them.
	Steps    []ContextStep
	Parts    []ContextPart
	Complete bool
	// LastCompaction is the latest compaction, nil for none; Reveal scrolls
	// the transcript to it, nil where it cannot.
	LastCompaction *ContextCompaction

	// Total input includes cache reads. Current counts describe one request;
	// Input and Cached cover the session.
	CurrentInput, CurrentCached *uint64
	// PreviousCacheRate is the preceding request's measured percentage in
	// the same session, never a fallback to an older sample or another run.
	PreviousCacheRate *float64
	// Token counts are lower bounds if some responses or runs are missing.
	PartialTokens bool

	Turns                            *uint64
	Cost                             string
	Input, Output, Cached, Reasoning *uint64
	Tools                            []ContextTool
	ToolCalls                        *uint64
	Children, Delegated              uint64

	Active *uint64
	Phases []ContextPhase
	Speed  *float64

	// RecentSpeed/AvgSpeed and RecentFirstToken/AvgFirstToken separate the
	// latest observed step from the Bot's session/group average.
	RecentSpeed      *float64
	AvgSpeed         *float64
	RecentFirstToken *uint64
	AvgFirstToken    *uint64
	RecentTurns      *uint64
	AvgTurns         *float64
	RunCount         int

	Response, FirstToken, Elapsed        *uint64
	PairedResponse, WaitingAfterResponse *uint64

	// Peers lists the primary conversation and its distinct participating Bots
	// so telemetry popovers can switch perspectives in place.
	Peers []ContextMeterPeer
}

// ContextMeterPeer is one selectable Bot inside the composer telemetry popovers.
type ContextMeterPeer struct {
	ID        string
	RoleID    string
	Avatar    string
	Name      string
	TaskTitle string
	Model     string
	Status    string // running, waiting, completed, failed, idle
	Primary   bool
	RunCount  int
	Stats     *ContextStats
	Loading   bool
	OnSelect  func()
}

// ContextStep is a turn's latest request as a bar of the history.
type ContextStep struct {
	Speed        *float64
	FirstTokenUs *uint64
	ID           string
	Step         uint64
	Tokens       *uint64
	Estimated    bool
	Model        string
	Limit        uint64
	Parts        []ContextPart
	Complete     bool
}

// ContextPart is a category of the context: its label key, tokens and chart
// color (theme Chart index). Identified estimates the source text it found.
type ContextPart struct {
	Key        string
	Tokens     *uint64
	Chart      int
	Identified bool
}

// ContextTool is a tool and how often the session called it.
type ContextTool struct {
	Name  string
	Count uint64
}

// ContextPhase is a part of the session's active time: its label key,
// microseconds and chart color, -1 for the muted one.
type ContextPhase struct {
	Key    string
	Micros uint64
	Chart  int
}

// ContextCompaction is the latest compaction's outcome.
type ContextCompaction struct {
	Succeeded bool
	Reveal    func()
}

// ContextMeterState is a meter's popover: whether it shows, whether it shows
// the details, the history step chosen and the folds open.
type ContextMeterState struct {
	Open, Expanded bool
	Selected       string
	// ActivePopover keeps quota/tps/turns/context popovers mutually exclusive.
	ActivePopover string
	// Persistent open flags passed by address to kit.Popover so dismissal
	// handlers and overlay layer tracking always see stable pointers.
	quotaOpen, tpsOpen, turnsOpen bool
	// ActivePeer holds the selected Bot group ID ("" for primary).
	ActivePeer string
	// Compact narrows the strip on tight widths, keeping the context ring.
	Compact bool
	// Simple renders a single compact inline ring button (for Bot/Group composer
	// toolbars) with a consumer-friendly summary popover and no details drawer.
	Simple bool
	// SimpleFooter, when non-nil with Simple, replaces the developer telemetry
	// tiles with a custom footer (e.g. used & remaining credits) below the
	// context window and compaction summary.
	SimpleFooter func(*ui.Context)
	folds        map[string]bool
	// Metrics are the usage figures the summary lists under the context:
	// the providers' quotas as bars, then each owner's figures; nil for
	// none. The composer sets it each frame.
	Metrics func(c *ui.Context) MetricSet
}

func (s *ContextMeterState) fold(id string) bool { return s.folds[id] }

func (s *ContextMeterState) toggle(id string) {
	if s.folds == nil {
		s.folds = map[string]bool{}
	}
	s.folds[id] = !s.folds[id]
}

// percent is the part of the window used, -1 where either is unknown.
func (d *ContextStats) percent() float64 {
	if d.Tokens == nil || d.Limit == 0 {
		return -1
	}
	return float64(*d.Tokens) * 100 / float64(d.Limit)
}

// State is the occupancy in a word, as its i18n key, and its tone: measured
// against the compaction threshold where there is one, else against the
// window. The meter's name is the title and that word.
func (d *ContextStats) State() (string, kit.Tone) {
	switch {
	case d.Compacting:
		return "meter_compacting", kit.Info
	case d.Tokens == nil || d.Limit == 0:
		return "meter_state_unknown", kit.Neutral
	}
	whole := d.Limit
	if d.Threshold > 0 && d.Threshold < whole {
		whole = d.Threshold
	}
	switch f := float64(*d.Tokens) / float64(whole); {
	case f < 0.5:
		return "meter_state_plenty", kit.Info
	case f < 0.8:
		return "meter_state_filling", kit.Info
	case d.percent() >= 100:
		return "meter_state_near", kit.Negative
	}
	return "meter_state_near", kit.Caution
}

func (d *ContextStats) remaining(limit uint64) *uint64 {
	if d.Tokens == nil || limit == 0 {
		return nil
	}
	remaining := limit - min(limit, *d.Tokens)
	return &remaining
}

const contextUnknown = "—"

// ContextMeter is the composer's usage at the end of its context bar: a
// ring and the share of the window used. It opens a summary of the window,
// the session's pace and the usage figures, with session details on demand.
// The ring is muted until compaction is near.
func ContextMeter(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	if d == nil {
		return
	}
	if s.Simple {
		renderSimpleContextMeter(c, s, d)
		return
	}
	renderComposerTelemetryStrip(c, s, d)
}

func renderSimpleContextMeter(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	p := theme.Of(c)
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
	b := ui.ButtonBase(c.Key("context-meter")).Label(hint).Size(32, 32).Radius(16).Shrink(0).
		Center().Cursor(ui.CursorPointer)
	if b.Hovered() || s.Open {
		b.Background(p.Hover)
	}
	kit.Tooltip(c, b, hint)
	if s.Open {
		s.ActivePopover = popoverContext
	} else if s.ActivePopover == popoverContext {
		s.ActivePopover = ""
	}
	b.HasPopup(ui.PopupDialog).Expanded(s.Open).
		Children(func() {
			kit.Ring(c, max(pct, 0), d.Compacting, tone, "")
		}).
		OnClick(func() {
			next := !s.Open
			s.Open = next
			if next {
				s.ActivePopover = popoverContext
				s.quotaOpen, s.tpsOpen, s.turnsOpen = false, false, false
			} else if s.ActivePopover == popoverContext {
				s.ActivePopover = ""
			}
		})

	activeStats, loadingPeer := resolvePeerStats(s, d)
	var quotaMetrics []Metric
	if s.Metrics != nil {
		quotaMetrics = collectQuotaMetrics(s.Metrics(c).Lead)
	}
	panel := kit.Popover(c, b, &s.Open, func() {
		if len(d.Peers) > 1 {
			renderPeerSwitcher(c, s, d.Peers)
			ui.Divider(c.Key("peer-divider")).Background(p.Border)
		}
		viewStats := activeStats
		if viewStats == nil {
			if loadingPeer {
				viewStats = &ContextStats{}
			} else {
				viewStats = d
			}
		}
		_, window := c.Size()
		ui.Scroll(c.Key("simple-scroll")).FillWidth().MaxHeight(min(usagePanelHeight, max(window-usagePanelRoom, usagePanelLeast))).
			Padding(14, 16).Children(func() {
			renderSimpleContextBody(c, viewStats, quotaMetrics, s.SimpleFooter)
		})
	})
	if !s.Open && s.ActivePopover == popoverContext {
		s.ActivePopover = ""
	}
	if panel != (ui.Element{}) {
		width := float32(320)
		if s.SimpleFooter != nil {
			width = 280
		} else if len(quotaMetrics) > 0 {
			width = max(width, quotaPopoverWidth(quotaMetrics))
		}
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(0).Width(width)
		if len(d.Peers) > 1 {
			kit.Snapped(panel)
		}
	}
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

	ui.Column(c.Key("simple-body")).FillWidth().Gap(12).Children(func() {
		ui.Column(c.Key("window")).FillWidth().Gap(8).Children(func() {
			ui.Row(c.Key("share")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				share := i18n.T(c, key)
				if percent >= 0 && !d.Compacting {
					share = strings.ReplaceAll(i18n.T(c, "meter_used_percent"), "%{value}", percentLabel(percent))
				}
				ui.Text(c, share).FontSize(kit.RowFont).Grow(1).MinWidth(0).SingleLine()
				ui.Text(c, tokenLabel(d.Tokens, d.Estimated)+" / "+contextBoundLabel(d.Limit)).FontSize(kit.RowFont).
					FontFeatures("tnum").SingleLine().Shrink(0).TextColor(p.MutedForeground)
			})
			ui.Progress(c.Key("bar"), max(percent, 0)/100).FillWidth().Height(4).Label(i18n.T(c, "meter_title"))
			var notes []string
			if d.Threshold > 0 {
				notes = append(notes, strings.ReplaceAll(i18n.T(c, "meter_compact_at"), "%{value}", contextBoundLabel(d.Threshold)))
			}
			if d.Compactions > 0 {
				notes = append(notes, strings.ReplaceAll(i18n.T(c, "meter_compactions"), "%{count}", fmt.Sprint(d.Compactions)))
			}
			if len(notes) > 0 {
				ui.Text(c.Key("notes"), strings.Join(notes, " · ")).FontSize(kit.CaptionFont).TextColor(p.MutedForeground)
			}
		})

		if simpleFooter != nil {
			ui.Divider(c.Key("simple-footer-div")).Background(p.Border)
			simpleFooter(c)
			return
		}

		ui.Column(c.Key("stats")).FillWidth().Gap(8).Children(func() {
			renderTelemetryTileRow(c, "usage-row", [2][2]string{
				{i18n.T(c, "composer_tokens"), tokens},
				{i18n.T(c, "meter_cost"), cost},
			})
			ui.Row(c.Key("pace-row")).FillWidth().Gap(8).Children(func() {
				for i, tile := range [3][2]string{
					{i18n.T(c, "meter_speed"), speed},
					{i18n.T(c, "meter_first_output"), first},
					{i18n.T(c, "composer_turns"), turns},
				} {
					ui.Column(c.Key(fmt.Sprintf("pace-%d", i))).Grow(1).Basis(0).MinWidth(0).Padding(8, 10).Gap(4).Radius(10).
						Background(telemetryTileBackground(p)).Children(func() {
						ui.Text(c, tile[0]).FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground)
						ui.Text(c, tile[1]).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine()
					})
				}
			})
		})

		contextCache(c, d)
		if len(quotaMetrics) > 0 {
			ui.Divider(c.Key("quota-div")).Background(p.Border)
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
	b := ui.ButtonBase(c.Key("context-meter")).Label(hint).Height(24).PaddingX(8).Gap(6).Radius(12).Shrink(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if b.Hovered() || s.Open {
		b.Background(theme.Of(c).Hover)
	}
	kit.Tooltip(c, b, hint)
	if s.Open {
		s.ActivePopover = popoverContext
	} else if s.ActivePopover == popoverContext {
		s.ActivePopover = ""
	}
	b.HasPopup(ui.PopupDialog).Expanded(s.Open).
		Children(func() {
			kit.Ring(c, percent, d.Compacting, tone, "")
			if d.percent() >= 0 {
				ui.Text(c, percentLabel(d.percent())).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().
					TextColor(theme.Of(c).MutedForeground)
			}
		}).
		OnClick(func() {
			next := !s.Open
			s.Open = next
			if next {
				s.ActivePopover = popoverContext
				s.quotaOpen, s.tpsOpen, s.turnsOpen = false, false, false
			} else if s.ActivePopover == popoverContext {
				s.ActivePopover = ""
			}
		})
	activeStats, loadingPeer := resolvePeerStats(s, d)
	panel := kit.Popover(c, b, &s.Open, func() {
		if len(d.Peers) > 1 {
			renderPeerSwitcher(c, s, d.Peers)
			ui.Divider(c.Key("peer-divider")).Background(theme.Of(c).Border)
		}
		viewStats := activeStats
		if viewStats == nil {
			if loadingPeer {
				viewStats = &ContextStats{}
			} else {
				viewStats = d
			}
		}
		if s.Expanded {
			contextFull(c, s, viewStats)
			return
		}
		_, window := c.Size()
		ui.Scroll(c.Key("summary-scroll")).FillWidth().MaxHeight(min(usagePanelHeight, max(window-usagePanelRoom, usagePanelLeast))).
			PaddingX(16).Children(func() {
			contextSummary(c, s, viewStats)
		})
		contextToggle(c, s)
	})
	if !s.Open && s.ActivePopover == popoverContext {
		s.ActivePopover = ""
	}
	if panel != (ui.Element{}) {
		width := float32(320)
		if s.Expanded {
			width = 360
		}
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(0).Width(width)
		if len(d.Peers) > 1 {
			kit.Snapped(panel)
		}
	}
}

// contextSummary is the meter's card: the window's share used over its bar
// with the compaction line and the cache's hit rate, the session's pace in
// four tiles, then the usage figures (ContextMeterState.Metrics).
func contextSummary(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	p := theme.Of(c)
	key, _ := d.State()
	percent := d.percent()
	ui.Column(c.Key("summary")).FillWidth().Padding(14, 0).Gap(12).Children(func() {
		ui.Column(c.Key("window")).FillWidth().Gap(8).Children(func() {
			ui.Row(c.Key("share")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				share := i18n.T(c, key)
				if percent >= 0 && !d.Compacting {
					share = strings.ReplaceAll(i18n.T(c, "meter_used_percent"), "%{value}", percentLabel(percent))
				}
				ui.Text(c, share).FontSize(kit.RowFont).Grow(1).MinWidth(0).SingleLine()
				ui.Text(c, tokenLabel(d.Tokens, d.Estimated)+" / "+contextBoundLabel(d.Limit)).FontSize(kit.RowFont).
					FontFeatures("tnum").SingleLine().Shrink(0).TextColor(p.MutedForeground)
			})
			ui.Progress(c.Key("bar"), max(percent, 0)/100).FillWidth().Height(4).Label(i18n.T(c, "meter_title"))
			rate, hasRate := CacheHitRate(d.CurrentInput, d.CurrentCached)
			if d.Threshold > 0 || hasRate {
				ui.Row(c.Key("notes")).FillWidth().Wrap().Gap(8).Justify(ui.SpaceBetween).Children(func() {
					if d.Threshold > 0 {
						ui.Text(c, i18n.T(c, "meter_compact_at", "value", contextBoundLabel(d.Threshold))).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					}
					if hasRate {
						ui.Text(c, i18n.T(c, "meter_request_cache")+" "+CacheHitLabel(rate)).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.MutedForeground)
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
	ui.Column(c.Key("pace")).FillWidth().Gap(8).Children(func() {
		for row := 0; row < 4; row += 2 {
			ui.Row(c.Key(row)).FillWidth().Gap(8).Children(func() {
				for _, tile := range tiles[row : row+2] {
					ui.Column(c.Key(tile[0])).Grow(1).Basis(0).MinWidth(0).Padding(8, 10).Gap(4).Radius(10).
						Background(telemetryTileBackground(p)).Children(func() {
						ui.Text(c, tile[0]).FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground)
						ui.Text(c, tile[1]).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine()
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
			ui.Divider(c.Key(fmt.Sprint("figures-divider/", i))).Background(p.Border)
		}
		ui.Column(c.Key(fmt.Sprint("figures/", i))).FillWidth().Children(func() {
			for _, m := range group {
				ui.Row(c.Key(m.ID)).FillWidth().MinWidth(0).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
					if m.Icon != nil {
						ui.Icon(c, m.Icon).FontSize(14).Shrink(0).TextColor(p.MutedForeground)
					}
					ui.Text(c, m.Label).FontSize(kit.RowFont).Grow(1).MinWidth(0).SingleLine().TextColor(p.MutedForeground)
					ui.Text(c, m.Value).FontSize(kit.RowFont).Shrink(0).FontFeatures("tnum").SingleLine()
				})
			}
		})
	}
}

// Cached input and reasoning are subsets, not additional tokens.
func (d *ContextStats) totalTokens() string {
	if d.Input == nil && d.Output == nil {
		return contextUnknown
	}
	var n uint64
	if d.Input != nil {
		n += *d.Input
	}
	if d.Output != nil {
		n += *d.Output
	}
	return d.usageCount(n)
}

func (d *ContextStats) usageCount(n uint64) string {
	if d.PartialTokens {
		return fmt.Sprintf("≥ %d", n)
	}
	return Count(int(n))
}

// CacheHitRate returns the percentage of input tokens read from cache.
// A missing measurement is distinct from a reported zero.
func CacheHitRate(input, cached *uint64) (float64, bool) {
	if input == nil || *input == 0 || cached == nil || *cached > *input {
		return 0, false
	}
	return float64(*cached) * 100 / float64(*input), true
}

// Reserve the two endpoints for actual zero and full cache hits.
func CacheHitLabel(rate float64) string {
	rounded := math.Round(rate*10) / 10
	if rounded == 100 && rate < 100 {
		return ">99.9%"
	}
	if rounded == 0 && rate > 0 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", rounded)
}

func contextBoundLabel(n uint64) string {
	if n == 0 {
		return contextUnknown
	}
	return tokenLabel(&n, false)
}

// contextToggle is the popover's last row: Show details under the summary,
// Show less under the details.
func contextToggle(c *ui.Context, s *ContextMeterState) {
	p := theme.Of(c)
	label, icon := i18n.T(c, "meter_show_details"), icons.ChevronDown
	if s.Expanded {
		label, icon = i18n.T(c, "meter_hide_details"), icons.ChevronUp
	}
	ui.Divider(c.Key("toggle-divider")).Background(p.Border)
	b := ui.ButtonBase(c.Key("details")).Label(label).FillWidth().Height(36).PaddingX(16).Gap(6).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Expanded(s.Expanded).TextColor(p.MutedForeground)
	if b.Hovered() {
		b.TextColor(p.Foreground)
	}
	b.OnClick(func() { s.Expanded = !s.Expanded }).Children(func() {
		ui.Text(c, label).FontSize(kit.RowFont).Grow(1).SingleLine()
		ui.Icon(c, icon).FontSize(14)
	})
}

// percentLabel writes a share with one decimal under 10%, whole above.
func percentLabel(v float64) string {
	if v < 10 {
		return fmt.Sprintf("%.1f%%", v)
	}
	return fmt.Sprintf("%.0f%%", math.Min(v, 999))
}

// contextDuration writes microseconds as the statistics do: milliseconds
// under a second, seconds under a minute, then minutes and seconds.
func contextDuration(c *ui.Context, us uint64) string {
	switch {
	case us < 1_000_000:
		return strings.ReplaceAll(i18n.T(c, "meter_duration_ms"), "%{value}", fmt.Sprintf("%.1f", float64(us)/1000))
	case us < 60_000_000:
		return strings.ReplaceAll(i18n.T(c, "meter_duration_s"), "%{value}", fmt.Sprintf("%.2f", float64(us)/1_000_000))
	}
	return strings.NewReplacer("%{minutes}", fmt.Sprint(us/60_000_000), "%{seconds}", fmt.Sprint(us/1_000_000%60)).
		Replace(i18n.T(c, "meter_minutes"))
}

// tokenLabel is a token count, marked ≈ where estimated, — where unknown.
func tokenLabel(n *uint64, estimated bool) string {
	if n == nil {
		return contextUnknown
	}
	if estimated {
		return "≈ " + Count(int(*n))
	}
	return Count(int(*n))
}

// chartColor is a ContextPart's or ContextPhase's color: a chart color by its
// index from 1, the muted text color for -1.
func chartColor(p *theme.Palette, i int) ui.Color {
	if i < 1 || i > theme.ChartColors {
		return p.MutedForeground
	}
	return p.Chart[i-1]
}
