//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Grid lays cards out two to a row, 12 apart.
func Grid(c *ui.Context, cards func()) ui.Element {
	return ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(12), s.Width(s.Fill)).Children(cards)
}

// ResourceCard opens from its summary. Its actions are separate controls,
// shown as requested while the pointer or keyboard focus is inside the card.
func ResourceCard(c *ui.Context, key any, title, description string, tile func(), open func(), actions func(hovered bool)) {
	card := CardSurface(c, ui.Row().Key(key).Style(s.MinWidth(0), s.Gap(12), s.Padding(12, 16), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			return s.Of(s.Radius(p.RadiusLg), s.BorderColor(p.Border))
		}), ui.Animate(&controlHover)))
	hover := ui.NewSignal(false)
	card.OnHover(hover.Set)
	active := ui.NewMemo(func() bool { return hover.Get() || card.FocusWithin() })
	if open != nil {
		card.Style(s.Dynamic(func() s.Attr {
			if !active.Get() {
				return s.Attr{}
			}
			p := theme.Of(c)
			return s.Of(s.Background(p.Hover), s.BorderColor(p.Foreground.Alpha(0.16)))
		}))
	}
	card.Children(func() {
		b := ui.ButtonBase().Key("summary").Label(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(12), s.Justify(s.Start))
		if open != nil {
			b.Style(s.Cursor(s.CursorPointer)).OnClick(open)
		}
		b.Children(func() {
			if tile != nil {
				ui.Row().Style(s.Shrink(0)).Children(tile)
			}
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(TitleGap)).Children(func() {
				ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.TextColor(func() s.Color { return theme.Of(c).SurfaceForeground }))
				ui.Text(description).Style(s.FontSize(CaptionFont), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).Description() }))
			})
		})
		if actions != nil {
			ui.Row().Style(s.Shrink(0), s.Gap(8)).Children(func() {
				ui.Dynamic(func() { actions(active.Get()) })
			})
		}
	})
}
