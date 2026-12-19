//go:build !mygo1

package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PanelInset keeps tab contents away from the outer card edges.
const PanelInset = 14

// InspectorGap separates sections in a context panel.
const InspectorGap float32 = 8

var inspectorEase = ui.CubicBezier(.25, .1, .25, 1)

// InspectorLabel keeps disclosure targets transparent in all input modes.
func InspectorLabel(c *ui.Context, b ui.Element) ui.Element {
	p := theme.Of(c)
	if b.Hovered() || b.FocusVisible() {
		return b.TextColor(p.BodyInk())
	}
	return b.TextColor(p.HeadingInk())
}

// InspectorChevron rotates in place so the section label never shifts.
func InspectorChevron(c *ui.Context, open bool) {
	arrow := ui.Icon(c, icons.ChevronRight).FontSize(14).Shrink(0)
	var angle float32
	if open {
		angle = 90
	}
	if !c.Preferences().ReduceMotion {
		angle = arrow.AnimateWith("angle", angle, 150*time.Millisecond, inspectorEase)
	}
	arrow.Rotate(angle)
}

// InspectorScroll keeps context panels aligned under the shared tab strip.
func InspectorScroll(c *ui.Context) ui.Element {
	scroll := ui.Scroll(c).Fill().MinHeight(0).Padding(12, PanelInset, 18, PanelInset)
	FadeScrollEdges(scroll)
	return scroll
}

// InspectorDivider separates sections without introducing a second surface.
func InspectorDivider(c *ui.Context, key string) {
	ui.Row(c.Key("rule-" + key)).FillWidth().PaddingX(6).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(theme.Of(c).WorkspaceBorder().Alpha(0.4))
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
		ink = p.HeadingInk()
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
			Justify(ui.Start).AlignItems(ui.Center).Radius(pal.Radius).Cursor(ui.CursorPointer)
		InspectorLabel(c, b)
		b.OnClick(func() { *expanded = !*expanded }).Children(func() {
			ui.Icon(c, chevron).FontSize(12)
			ui.Text(c, label).FontSize(RowFont).SingleLine()
		})
	})
}

// Give the hover surface room in the panel gutter without moving either
// edge of the content away from the section heading and divider.
const inspectorRowPad = 7

func inspectorSurface(c *ui.Context, row ui.Element) ui.Element {
	return row.AlignSelf(ui.Stretch).MinWidth(0).MarginX(-inspectorRowPad).PaddingX(inspectorRowPad).Radius(theme.Of(c).Radius)
}

// InspectorButton draws a full-width action aligned with the section content.
func InspectorButton(c *ui.Context, title string) ui.Element {
	b := inspectorSurface(c, ui.ButtonBase(c)).Label(title).Height(44).Gap(11).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
	if b.Hovered() || b.FocusVisible() {
		b.Background(theme.Of(c).Hover)
	}
	return b
}

// InspectorActionRow keeps the open and menu targets in one hover surface.
func InspectorActionRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content func(), menu func(*Menu)) {
	InspectorStatusRow(c, id, title, menuLabel, disabled, open, content, nil, menu)
}

// InspectorStatusRow replaces the trailing status with a floating menu on
// hover or keyboard focus. The status keeps its measured width in both states.
func InspectorStatusRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content, status func(), menu func(*Menu)) {
	pal := theme.Of(c)
	row := inspectorSurface(c, ui.Row(c.Key(id))).Height(44).AlignItems(ui.Center)
	row.Children(func() {
		body := ui.ButtonBase(c.Key("open")).Label(title).Grow(1).Basis(0).MinWidth(0).Height(44).Gap(11).Justify(ui.Start).AlignItems(ui.Center).Disabled(disabled).Cursor(ui.CursorPointer).OnClick(open)
		var tail ui.Element
		body.Children(func() {
			content()
			if status != nil {
				tail = ui.Row(c.Key("status-slot")).AlignItems(ui.Center).Gap(7).MinWidth(0).Shrink(0).MaxWidthPercent(57).Children(status)
			}
		})
		MenuButton(c.Key("more"), id, func(btn ui.Element) {
			visible := !disabled && (row.Hovered() || body.FocusVisible() || btn.FocusVisible() || body.Hovered() || btn.Hovered() || MenuOpen(c, id))
			IconLook(c, btn.Disabled(disabled), icons.EllipsisVertical, menuLabel, "", 30, false)
			if !visible || status != nil {
				btn.Absolute().Right(inspectorRowPad).Top(7)
			}
			if visible {
				row.Background(pal.Hover)
				if status != nil {
					tail.Opacity(0).PassThrough()
				}
			} else {
				btn.Opacity(0).PassThrough()
			}
		}, menu, MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
}
