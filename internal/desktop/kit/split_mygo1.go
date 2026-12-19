//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SplitButton joins the main action and a separate menu trigger. Disabling
// the main action leaves the other actions available through the trigger.
func SplitButton(c *ui.Context, id, label, more string, o SplitProps, build func(m *Menu)) ui.Element {
	h, text := float32(32), float32(14)
	if o.Small {
		h, text = 28, 13
	}
	look := func(b ui.Element) ui.Element {
		return b.Style(s.Height(h), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			return s.Of(s.Background(p.ButtonSecondary), s.TextColor(p.ButtonSecondaryForeground),
				s.Hover(s.Background(p.ButtonSecondaryHover)), s.Pressed(s.Background(p.ButtonSecondaryActive)))
		}))
	}
	border := func() s.Color { return theme.Of(c).Border }
	var main ui.Element
	ui.Row().Key(id).Style(s.Height(h), s.Shrink(0), s.Radius(func() float32 { return theme.Of(c).Radius }),
		s.BorderWidth(1), s.BorderColor(border), s.Overflow(s.Clip), s.When(o.Fill, s.Width(s.Fill))).Children(func() {
		main = look(ui.ButtonBase().Key("main").Label(label).Disabled(o.Disabled).DimDisabled(false)).Style(
			s.Grow(1), s.Gap(6), s.PaddingX(12), s.Disabled(s.Opacity(.5)))
		main.Children(func() {
			if o.Icon != nil {
				ui.Icon(o.Icon).Style(s.FontSize(text))
			}
			ui.Text(label).Style(s.FontSize(text), s.SingleLine(true))
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(border), s.Shrink(0))
		MenuButton(c, id, func(b ui.Element) {
			Tooltip(c, look(b.Key("more").Label(more)).Style(s.Width(h-4)), more)
			b.Children(func() { ui.Icon(icons.ChevronDown).Style(s.FontSize(text)) })
		}, build, MenuOptions{At: s.AnchorBottomEnd, Self: s.AnchorTopEnd})
	})
	return main
}
