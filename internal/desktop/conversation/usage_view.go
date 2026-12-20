package conversation

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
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
	ordered := func(figures []Metric) []Metric {
		slices.SortStableFunc(figures, func(a, b Metric) int { return cmp.Compare(a.Order, b.Order) })
		return figures
	}
	ui.Row().Key("usage").Style(style.Gap(12), style.Align(style.Center), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground })).Children(func() {
		for _, m := range ordered(slices.Clone(lead)) {
			usageFigure(c, m)
		}
		if compact {
			usageButton(c, groups, open)
			return
		}
		for _, m := range ordered(slices.Concat(groups...)) {
			usageFigure(c, m)
		}
	})
}

// usageFigure is one figure and its hover card over its end.
func usageFigure(c *ui.Context, m Metric) {
	item := ui.Row().Key(m.ID).Style(style.Gap(4), style.Align(style.Center), style.Shrink(0))
	item.Children(func() {
		if m.Icon != nil {
			ui.Icon(m.Icon).Style(style.FontSize(14))
		}
		ui.Text(m.Value).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
	})
	UsageCard(c, item, m)
}

// UsageCard shows the figures' hover card over item's end: each figure's
// label, value and rows, as a figure of the context bar shows its own, with a
// divider between two. Settings shows a channel's account figures in it.
func UsageCard(c *ui.Context, item ui.Element, figures ...Metric) {
	if len(figures) == 0 {
		return
	}
	allStandard := true
	for _, m := range figures {
		if m.Panel != nil {
			allStandard = false
			break
		}
	}
	useQuotaTiles := allStandard && hasMeterRows(figures)
	item.TooltipPlacement(ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 6})
	label := figures[0].Label
	if label == "" {
		label = i18n.T(c, "composer_statistics")
	}
	ui.TooltipBase(item, label, func(card ui.Element) {
		if kit.TipsHidden(c) {
			card.Hidden(true)
			return
		}
		kit.Anchored(card, item, kit.CardLayer)
		kit.Floating(c, card).Style(style.Padding(14, 16), style.Width(func() float32 { return usageCardWidth(c, figures) }), kit.TipMotion(kit.Top))
		ui.Dynamic(func() {
			p := theme.Of(c)
			if useQuotaTiles {
				renderQuotaPopoverBody(c, figures)
				return
			}
			if len(figures) == 1 {
				usageDetails(c, figures[0])
				return
			}
			ui.Column().Key("figures").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12)).Children(func() {
				for i, m := range figures {
					if i > 0 {
						ui.Divider().Key(fmt.Sprint("divider/", i)).Style(style.Background(p.Border))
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
		if winW := c.Size().Get().Width; winW > 48 {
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
	line := func(key any, label, value string) {
		ui.Row().Key(key).Style(style.Width(style.Fill), style.MinWidth(0), style.Height(26), style.Gap(16), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
			ui.Text(value).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(0), style.FontFeatures("tnum"),
				style.TextColor(p.PopoverForeground))
		})
	}
	ui.Column().Key(m.ID).Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
		line("summary", m.Label, m.Value)
		for i, row := range m.Rows {
			line(i, row.Label, row.Value)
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
	// It looks as the figures beside it do, with no fill: the pointer over
	// it or its popover open brighten its text.
	b := ui.ButtonBase().Key("usage").Label(func() string { return i18n.T(c, "composer_statistics") }).Style(style.Height(28),
		style.Gap(4), style.Shrink(0), style.Cursor(style.CursorPointer), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
	shown := ui.NewSignal(*open)
	ui.Watch(shown.Get, func(next, _ bool) { *open = next })
	b.Style(style.Dynamic(func() style.Attr {
		bright := style.TextColor(theme.Of(c).Foreground)
		return style.Of(style.Hover(bright), style.When(shown.Get(), bright))
	})).HasPopup(ui.PopupDialog).OnClick(func() { shown.Set(!shown.Peek()) })
	b.Children(func() {
		ui.Icon(icons.ChartPie).Style(style.FontSize(14))
		ui.Text(first.Value).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
	})

	figures := func() {
		ui.ScrollView().Key("figures").Style(style.Width(style.Fill), usageMaxHeight(c), style.Gap(12)).Children(func() {
			shown := 0
			for _, group := range groups {
				if len(group) == 0 {
					continue
				}
				if shown > 0 {
					ui.Divider().Key(fmt.Sprint("divider/", shown)).Style(style.Background(func() style.Color { return theme.Of(c).Border }))
				}
				shown++
				for _, m := range group {
					usageDetails(c, m)
				}
			}
		})
	}
	width := style.Width(func() float32 { return usageCardWidth(c, []Metric{*first}) })
	place := ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 6}
	b.TooltipPlacement(place)
	ui.TooltipBase(b, func() string { return i18n.T(c, "composer_statistics") }, func(card ui.Element) {
		if shown.Peek() || kit.TipsHidden(c) {
			card.Hidden(true)
			return
		}
		kit.Anchored(card, b, kit.CardLayer)
		kit.Floating(c, card).Style(style.Padding(12, usageInset), width, kit.TipMotion(kit.Top))
		ui.Dynamic(figures)
	})
	kit.Popover(c, b, shown, func(panel ui.Element) {
		panel.Style(style.Padding(12, usageInset), width)
		ui.Dynamic(figures)
	}, place)
}

func usageMaxHeight(c *ui.Context) style.Attr {
	return style.MaxHeight(func() float32 {
		return min(usagePanelHeight, max(c.Size().Get().Height-usagePanelRoom, usagePanelLeast))
	})
}
