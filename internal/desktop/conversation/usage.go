package conversation

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Metric is a figure of the context bar: its label, icon and value as shown,
// and what its hover card lists under them (conversation/usage.rs Metric,
// usage/external.rs). Rows without a meter come first, the meters after a
// divider. Panel, a package's own details, takes the rows' place; Width is
// the card's, 0 for usageWidth. Order places the figure among those drawn
// side by side, whatever its group.
type Metric struct {
	// ID keys the figure among those of the bar.
	ID       string
	Order    int
	Label    string
	Subtitle string
	Model    string
	Primary  bool
	Icon     *ui.SVG
	Value    string
	Rows     []Row
	Width    float32
	Panel    func(c *ui.Context)
}

// MetricSet is a composer's usage figures: the providers' (lead) and each
// owner's (groups), as the context meter's summary lists them.
type MetricSet struct {
	Lead   []Metric
	Groups [][]Metric
}

// Row is a line of a metric's card: a label and its value, and with Meter a
// bar filled to Progress, 0 to 100.
type Row struct {
	Key          string
	Label, Value string
	Detail       string
	Meter        bool
	Progress     float64
}

// Metrics are a sample conversation's tokens, speed, cost, cache and turns.
// A live session's are the packages' (the statistics and footer slots).
func Metrics(c *ui.Context, u *Usage) []Metric {
	if u == nil {
		return nil
	}
	return []Metric{
		{ID: "composer_tokens", Order: 0, Label: i18n.T(c, "composer_tokens"), Icon: icons.ChartPie, Value: Count(u.Tokens)},
		{ID: "composer_speed", Order: 10, Label: i18n.T(c, "composer_speed"), Icon: icons.Gauge, Value: fmt.Sprintf("%.0f/s", u.Speed)},
		{ID: "composer_cost", Order: 20, Label: i18n.T(c, "composer_cost"), Icon: icons.DollarSign, Value: fmt.Sprintf("%.2f", u.Cost)},
		{ID: "composer_cache", Order: 30, Label: i18n.T(c, "composer_cache"), Icon: icons.MemoryStick, Value: Count(u.Cached)},
		{ID: "composer_turns", Order: 40, Label: i18n.T(c, "composer_turns"), Icon: icons.MessagesSquare, Value: fmt.Sprint(u.Turns)},
	}
}

// Count writes a token count short: 950, 1.2k, 3.4M.
func Count(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return trim(fmt.Sprintf("%.1f", float64(n)/1000)) + "k"
	}
	return trim(fmt.Sprintf("%.1f", float64(n)/1_000_000)) + "M"
}

func trim(s string) string {
	if len(s) > 2 && s[len(s)-2:] == ".0" {
		return s[:len(s)-2]
	}
	return s
}

// UsageBar is the context bar's metrics (conversation/live/context.rs
// context_bar, usage.rs render_groups): each a 14 DIP icon and its value in
// muted 14, with a hover card of its label, value and rows. lead, the
// providers' figures, stay side by side at any width; groups, one owner's
// figures each, are one button below the composer's compact width, whose
// popover is open while *open is true and lists the groups divided. Figures
// side by side follow their Order, the groups' mixed as the reference's.
func UsageBar(c *ui.Context, lead []Metric, groups [][]Metric, compact bool, open *bool) {
	total := len(lead)
	for _, group := range groups {
		total += len(group)
	}
	if total == 0 {
		return
	}
	p := theme.Of(c)
	ordered := func(figures []Metric) []Metric {
		slices.SortStableFunc(figures, func(a, b Metric) int { return cmp.Compare(a.Order, b.Order) })
		return figures
	}
	ui.Row(c.Key("usage")).Gap(12).AlignItems(ui.Center).TextColor(p.MutedForeground).Children(func() {
		for _, m := range ordered(slices.Clone(lead)) {
			usageFigure(c.Key("lead/"+m.ID), m)
		}
		if compact {
			usageButton(c, groups, open)
			return
		}
		for _, m := range ordered(slices.Concat(groups...)) {
			usageFigure(c.Key(m.ID), m)
		}
	})
}

// usageFigure is one figure and its hover card over its end.
func usageFigure(c *ui.Context, m Metric) {
	item := ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0)
	item.Children(func() {
		if m.Icon != nil {
			ui.Icon(c, m.Icon).FontSize(14)
		}
		ui.Text(c, m.Value).FontSize(kit.RowFont).SingleLine()
	})
	UsageCard(c, item, m)
}

// UsageCard shows the figures' hover card over item's end: each figure's
// label, value and rows, as a figure of the context bar shows its own, with a
// divider between two. Settings shows a channel's account figures in it.
func UsageCard(c *ui.Context, item ui.Element, figures ...Metric) {
	if len(figures) == 0 || kit.TipsHidden(c) {
		return
	}
	p := theme.Of(c)
	allStandard := true
	for _, m := range figures {
		if m.Panel != nil {
			allStandard = false
			break
		}
	}
	useQuotaTiles := allStandard && hasMeterRows(figures)
	ui.TooltipBase(c, item, func(card ui.Element) {
		kit.Anchored(card, item, kit.CardLayer)
		styled := kit.Floating(c, card).AttachTo(item, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 6, 0).Padding(14, 16).
			Width(usageCardWidth(c, figures)).AttachedOrigin().Transition(kit.TipMotion(kit.Top))
		if p.Dark {
			styled.NoShadow().Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.24))
		} else {
			styled.NoShadow().Shadow(0, 3, 12, 0, ui.RGBA(0, 0, 0, 0.08))
		}
		card.Children(func() {
			if useQuotaTiles {
				renderQuotaPopoverBody(c, figures)
				return
			}
			if len(figures) == 1 {
				usageDetails(c, figures[0])
				return
			}
			ui.Column(c.Key("figures")).FillWidth().MinWidth(0).Gap(12).Children(func() {
				for i, m := range figures {
					if i > 0 {
						ui.Divider(c.Key(fmt.Sprint("divider/", i))).Background(p.Border)
					}
					usageDetails(c, m)
				}
			})
		})
	})
}

// usageWidth is the figures' card and panel width; usageInset the room at
// their sides.
const (
	usageWidth = 300
	usageInset = 14
)

func hasMeterRows(figures []Metric) bool {
	for _, m := range figures {
		if m.Panel != nil {
			continue
		}
		for _, row := range m.Rows {
			if row.Meter {
				return true
			}
		}
	}
	return false
}

// usageCardWidth chooses the hover card width: explicit package width first,
// then the semantic quota tile width when meter rows are present, otherwise
// usageWidth.
func usageCardWidth(c *ui.Context, figures []Metric) float32 {
	if len(figures) > 0 && figures[0].Width > 0 {
		return figures[0].Width
	}
	if hasMeterRows(figures) {
		w := quotaPopoverWidth(figures)
		if winW, _ := c.Size(); winW > 48 {
			w = min(w, winW-48)
		}
		return w
	}
	return usageWidth
}

// usageDetails is a figure's card: its package's own panel, semantic quota
// tiles when it carries meter rows, or its label, value and plain rows.
func usageDetails(c *ui.Context, m Metric) {
	if m.Panel != nil {
		m.Panel(c)
		return
	}
	if hasMeterRows([]Metric{m}) {
		renderQuotaPopoverBody(c, []Metric{m})
		return
	}
	p := theme.Of(c)
	line := func(c *ui.Context, label, value string) {
		ui.Row(c).FillWidth().MinWidth(0).Height(26).Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Grow(1).MinWidth(0).TextColor(p.MutedForeground)
			ui.Text(c, value).FontSize(kit.RowFont).SingleLine().Shrink(0).FontFeatures("tnum").TextColor(p.PopoverForeground)
		})
	}
	ui.Column(c.Key(m.ID)).FillWidth().MinWidth(0).Children(func() {
		line(c.Key("summary"), m.Label, m.Value)
		for i, row := range m.Rows {
			line(c.Key(fmt.Sprint("row/", i)), row.Label, row.Value)
		}
	})
}

// usageButton is a button in muted text with the chart icon and the first
// figure, the tokens. A hover shows every figure and its rows in a
// card, group after group with a divider between; a click holds them in a
// popover (conversation/usage/summary.rs).
func usageButton(c *ui.Context, groups [][]Metric, open *bool) {
	var first *Metric
	for _, group := range groups {
		if len(group) > 0 {
			first = &group[0]
			break
		}
	}
	if first == nil {
		return
	}
	p := theme.Of(c)
	// It looks as the figures beside it do, with no fill: the pointer over
	// it or its popover open brighten its text.
	b := ui.ButtonBase(c.Key("usage")).Label(i18n.T(c, "composer_statistics")).
		Height(28).Gap(4).Shrink(0).Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
	if *open || b.Hovered() {
		b.TextColor(p.Foreground)
	}
	b.HasPopup(ui.PopupDialog).Expanded(*open).OnClick(func() { *open = !*open })
	b.Children(func() {
		ui.Icon(c, icons.ChartPie).FontSize(14)
		ui.Text(c, first.Value).FontSize(kit.RowFont).SingleLine()
	})
	_, window := c.Size()
	figures := func() {
		ui.Scroll(c.Key("figures")).FillWidth().MaxHeight(min(usagePanelHeight, max(window-usagePanelRoom, usagePanelLeast))).Gap(12).Children(func() {
			shown := 0
			for _, group := range groups {
				if len(group) == 0 {
					continue
				}
				if shown > 0 {
					ui.Divider(c.Key(fmt.Sprint("divider/", shown))).Background(p.Border)
				}
				shown++
				for _, m := range group {
					usageDetails(c, m)
				}
			}
		})
	}
	width := usageCardWidth(c, []Metric{*first})
	if !*open && !kit.TipsHidden(c) {
		ui.TooltipBase(c, b, func(card ui.Element) {
			kit.Anchored(card, b, kit.CardLayer)
			kit.Floating(c, card).AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 6, 0).Padding(12, usageInset).
				Width(width).AttachedOrigin().Transition(kit.TipMotion(kit.Top))
			card.Children(figures)
		})
	}
	kit.Popover(c, b, open, figures).AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 6, 0).
		Padding(12, usageInset).Width(width)
}

// usagePanelHeight bounds the compact button's panel, which scrolls past it:
// the window's height less usagePanelRoom where that is less, and never
// under usagePanelLeast (summary.rs: the viewport less 80, at most 560).
const (
	usagePanelHeight = 560
	usagePanelRoom   = 80
	usagePanelLeast  = 100
)

// UsageContext is a sample conversation's usage as the context meter reads
// it: the context used of the window where the usage knows the window, with
// the compaction at four fifths of it, the tokens, cost, speed and turns. A
// sample has no requests, so its details hold no history, time or
// connection.
func UsageContext(u *Usage, model string) *ContextStats {
	if u == nil {
		return nil
	}
	d := &ContextStats{Model: model, Cost: fmt.Sprintf("%.2f", u.Cost)}
	if u.Window > 0 {
		used := uint64(math.Max(0, math.Min(1, u.Context))*float64(u.Window) + 0.5)
		d.Tokens, d.Limit, d.Threshold = &used, uint64(u.Window), uint64(u.Window)*4/5
	}
	tokens, cached, turns, speed := uint64(u.Tokens), uint64(u.Cached), uint64(u.Turns), u.Speed
	d.Input, d.Cached, d.Turns, d.Speed = &tokens, &cached, &turns, &speed
	return d
}
