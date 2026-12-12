package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PanelInset keeps tab contents away from the outer card edges.
const PanelInset = 14

// InspectorGap separates sections in a context panel.
const InspectorGap float32 = 14

// InspectorScroll keeps context panels aligned under the shared tab strip.
func InspectorScroll(c *ui.Context) ui.Element {
	scroll := ui.Scroll(c).Fill().MinHeight(0).Padding(12, PanelInset, 18, PanelInset)
	FadeScrollEdges(scroll)
	return scroll
}

// InspectorDivider separates sections without introducing a second surface.
func InspectorDivider(c *ui.Context, key string) {
	ui.Row(c.Key("rule-" + key)).FillWidth().PaddingX(6).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(theme.Of(c).WorkspaceBorder())
	})
}

// InspectorRows groups a heading and its rows.
func InspectorRows(c *ui.Context, key string) ui.Element {
	return ui.Column(c.Key(key)).FillWidth().MinWidth(0).Gap(2)
}

// InspectorHeading aligns section titles and trailing actions.
func InspectorHeading(c *ui.Context) ui.Element {
	return ui.Row(c.Key("heading")).FillWidth().Height(28).Gap(8).PaddingX(6).AlignItems(ui.Center).Justify(ui.SpaceBetween)
}

// InspectorValue keeps each property beside its value without crowding the icon.
// An optional placeholder keeps an unavailable property visible in secondary ink.
func InspectorValue(c *ui.Context, icon *ui.SVG, key, value string, placeholder ...string) {
	p := theme.Of(c)
	ink := p.Foreground
	if value == "" {
		if len(placeholder) == 0 {
			return
		}
		value = placeholder[0]
		ink = p.SecondaryInk()
	}
	ui.Row(c.Key(key)).FillWidth().MinHeight(34).Padding(6).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon).FontSize(IconFont).TextColor(p.MutedForeground).Shrink(0)
		ui.Text(c, i18n.T(c, key)).FontSize(RowFont).TextColor(p.MutedForeground).SingleLine().Shrink(0)
		v := ui.Text(c, value).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.End).TextColor(ink).
			FontSize(RowFont).LineHeight(1.4).MaxLines(2).Ellipsis("…")
		Tooltip(c, v, value)
	})
}

// InspectorList gives each section its own expansion state.
func InspectorList(c *ui.Context, count, limit int, row func(*ui.Context, int)) {
	box := ui.Column(c.Key("list")).FillWidth().MinWidth(0).Gap(SidebarRowGap)
	expanded := ui.Local(box, "expanded", func() bool { return false })
	box.Children(func() {
		n := count
		if !*expanded {
			n = min(count, limit)
		}
		for i := range n {
			row(c.Key(i), i)
		}
		if count <= limit {
			return
		}
		label, chevron := i18n.T(c, "sidebar_sessions_more"), icons.ChevronDown
		if *expanded {
			label, chevron = i18n.T(c, "sidebar_sessions_less"), icons.ChevronUp
		}
		pal := theme.Of(c)
		b := ui.ButtonBase(c.Key("more")).Label(label).FillWidth().Height(SidebarChildHeight).PaddingX(8).Gap(6).
			Justify(ui.Start).AlignItems(ui.Center).Radius(pal.Radius).TextColor(pal.MutedForeground).Cursor(ui.CursorPointer)
		if b.Hovered() {
			b.Background(pal.Hover)
		}
		b.OnClick(func() { *expanded = !*expanded }).Children(func() {
			ui.Icon(c, chevron).FontSize(12)
			ui.Text(c, label).FontSize(RowFont).SingleLine()
		})
	})
}

// InspectorActionRow keeps the open and menu targets in one hover surface.
// Keep the menu focusable and the content stable as the pointer moves.
func InspectorActionRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content func(), menu func(*Menu)) {
	pal := theme.Of(c)
	row := ui.Row(c.Key(id)).FillWidth().Height(36).PaddingX(4).Radius(pal.Radius).AlignItems(ui.Center).Gap(4)
	row.Children(func() {
		body := ui.ButtonBase(c.Key("open")).Label(title).Grow(1).MinWidth(0).Height(36).PaddingStart(4).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Disabled(disabled).Cursor(ui.CursorPointer).OnClick(open)
		body.Children(content)
		MenuButton(c.Key("more"), id, func(btn ui.Element) {
			visible := row.Hovered() || row.FocusWithin() || body.Hovered() || btn.Hovered() || MenuOpen(c, id)
			IconLook(c, btn.Disabled(disabled), icons.EllipsisVertical, menuLabel, "", 24, false)
			if visible {
				row.Background(pal.Hover)
			} else {
				btn.Opacity(0)
			}
		}, menu, MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
}
