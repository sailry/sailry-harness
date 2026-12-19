//go:build !mygo1

package conversation

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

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
		kit.Floating(c, card).AttachTo(item, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 6, 0).Padding(14, 16).
			Width(usageCardWidth(c, figures)).AttachedOrigin().Transition(kit.TipMotion(kit.Top))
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
