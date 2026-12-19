//go:build mygo1

package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PanelInset keeps tab contents away from the outer card edges.
const PanelInset = 14

// InspectorGap separates sections in a context panel.
const InspectorGap float32 = 8

// InspectorLabel keeps disclosure targets transparent in all input modes.
func InspectorLabel(c *ui.Context, b ui.Element) ui.Element {
	return b.Style(s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		return s.Of(s.TextColor(p.HeadingInk()), s.Hover(s.TextColor(p.BodyInk())), s.FocusVisible(s.TextColor(p.BodyInk())))
	}))
}

var inspectorTurn = &ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .25, 1)}, Pose: true}

// InspectorChevron follows the disclosure without displacing its label.
func InspectorChevron[V s.BoolValue](c *ui.Context, open V) {
	ui.Icon(icons.ChevronRight).Style(s.FontSize(14), s.Shrink(0), s.Rotate(0), s.When(open, s.Rotate(90)), ui.Animate(inspectorTurn))
}

// InspectorScroll keeps context panels aligned under the shared tab strip.
func InspectorScroll(c *ui.Context) ui.Element {
	scroll := ui.ScrollView().Style(s.Size(s.Fill), s.MinHeight(0), s.Padding(12, PanelInset, 18, PanelInset))
	FadeScrollEdges(scroll)
	return scroll
}

func InspectorDivider(c *ui.Context, key string) {
	ui.Row().Key("rule-"+key).Style(s.Width(s.Fill), s.PaddingX(6)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return theme.Of(c).WorkspaceBorder().Alpha(.4) }))
	})
}

func InspectorRows(c *ui.Context, key string) ui.Element {
	return ui.Column().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2))
}

func InspectorHeading(c *ui.Context) ui.Element {
	return ui.Row().Key("heading").Style(s.Width(s.Fill), s.Height(28), s.Gap(8), s.PaddingX(6), s.Align(s.Center), s.Justify(s.SpaceBetween))
}

// InspectorValue shows an unavailable property only if given a placeholder.
func InspectorValue(c *ui.Context, icon *ui.SVG, key, value string, placeholder ...string) {
	ink := func() s.Color { return theme.Of(c).Foreground }
	if value == "" {
		if len(placeholder) == 0 {
			return
		}
		value = placeholder[0]
		ink = func() s.Color { return theme.Of(c).HeadingInk() }
	}
	muted := func() s.Color { return theme.Of(c).MutedForeground }
	ui.Row().Key(key).Style(s.Width(s.Fill), s.MinHeight(34), s.Padding(6), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(IconFont), s.TextColor(muted), s.Shrink(0))
		ui.Text(func() string { return i18n.T(c, key) }).Style(s.FontSize(RowFont), s.TextColor(muted), s.SingleLine(true), s.Shrink(0))
		v := ui.Text(value).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.TextAlign(s.End), s.TextColor(ink),
			s.FontSize(RowFont), s.LineHeight(1.4), s.MaxLines(2), s.Ellipsis("…"))
		Tooltip(c, v, value)
	})
}

// InspectorList gives each section its own expansion state. Rows above the
// fold and the disclosure keep their identities while the extra rows toggle.
func InspectorList(c *ui.Context, count, limit int, row func(*ui.Context, int)) {
	ui.Column().Key("list").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(SidebarRowGap)).Children(func() {
		for i := range min(count, limit) {
			row(c, i)
		}
		if count <= limit {
			return
		}
		expanded := ui.NewSignal(false)
		ui.Show(expanded, func() {
			for i := max(0, limit); i < count; i++ {
				row(c, i)
			}
		})
		label := func() string {
			if expanded.Get() {
				return i18n.T(c, "sidebar_sessions_less")
			}
			return i18n.T(c, "sidebar_sessions_more")
		}
		b := ui.ButtonBase().Key("more").Label(label).Style(s.Width(s.Fill), s.Height(SidebarChildHeight), s.PaddingX(8), s.Gap(6),
			s.Justify(s.Start), s.Align(s.Center), s.Radius(func() float32 { return theme.Of(c).Radius }), s.Cursor(s.CursorPointer))
		InspectorLabel(c, b).OnClick(func() { expanded.Set(!expanded.Peek()) }).Children(func() {
			ui.Show(expanded, func() { ui.Icon(icons.ChevronUp).Style(s.FontSize(12)) }, func() { ui.Icon(icons.ChevronDown).Style(s.FontSize(12)) })
			ui.Text(label).Style(s.FontSize(RowFont), s.SingleLine(true))
		})
	})
}

// Extend hover into the gutter without moving content past the heading.
const inspectorRowPad = 7

func inspectorSurface(c *ui.Context, row ui.Element) ui.Element {
	return row.Style(s.AlignSelf(s.Stretch), s.MinWidth(0), s.MarginX(-inspectorRowPad), s.PaddingX(inspectorRowPad),
		s.Radius(func() float32 { return theme.Of(c).Radius }), s.Height(44), s.Align(s.Center))
}

func InspectorButton(c *ui.Context, title string) ui.Element {
	return inspectorSurface(c, ui.ButtonBase()).Label(title).Style(s.Gap(11), s.Justify(s.Start), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			hover := s.Background(theme.Of(c).Hover)
			return s.Of(s.Hover(hover), s.FocusVisible(hover))
		}))
}

func InspectorActionRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content func(), menu func(*Menu)) {
	InspectorStatusRow(c, id, title, menuLabel, disabled, open, content, nil, menu)
}

// InspectorStatusRow replaces the trailing status with a floating menu on
// hover or keyboard focus. The status keeps its measured width in both states.
func InspectorStatusRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content, status func(), menu func(*Menu)) {
	hovered := ui.NewSignal(false)
	row := inspectorSurface(c, ui.Row().Key(id)).OnHover(hovered.Set)
	row.Children(func() {
		body := ui.ButtonBase().Key("open").Label(title).Disabled(disabled).OnClick(open).Style(
			s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(44), s.Gap(11), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer))
		var tail ui.Element
		body.Children(func() {
			content()
			if status != nil {
				tail = ui.Row().Key("status-slot").Style(s.Align(s.Center), s.Gap(7), s.MinWidth(0), s.Shrink(0), s.MaxWidth(s.Percent(57))).Children(status)
			}
		})
		MenuButton(c, id, func(btn ui.Element) {
			visible := ui.NewMemo(func() bool {
				return !disabled && (hovered.Get() || body.FocusVisible() || btn.FocusVisible() || MenuOpen(c, id))
			})
			hidden := func() bool { return !visible.Get() }
			row.Style(s.Dynamic(func() s.Attr { return s.When(visible.Get(), s.Background(theme.Of(c).Hover)) }))
			IconLook(c, btn.Key("more").Disabled(disabled), icons.EllipsisVertical, menuLabel, "", 30, false)
			btn.PassThrough(hidden).Style(s.When(hidden, s.Opacity(0)), s.When(func() bool { return status != nil || hidden() },
				s.Position(s.Absolute), s.Right(inspectorRowPad), s.Top(7), s.ZIndex(1)))
			if status != nil {
				tail.PassThrough(visible).Style(s.When(visible, s.Opacity(0)))
			}
		}, menu, MenuOptions{At: s.AnchorBottomEnd, Self: s.AnchorTopEnd})
	})
}
