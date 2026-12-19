//go:build mygo1

package kit

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// List is a card of n rows, or its empty state when n is 0.
func List(c *ui.Context, n int, row func(i int), empty func()) {
	if n == 0 {
		box := ui.Column().Style(s.BorderWidth(1), s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			return s.Of(s.Radius(p.RadiusLg), s.BorderColor(p.Border))
		}))
		CardSurface(c, box).Children(empty)
		return
	}
	Card(c, func() {
		for i := range n {
			Bleed(c, i, func() { row(i) })
		}
	})
}

// Toolbar is a page's row over its list: a title with a count, a search
// field, and actions after it. count < 0 hides it; query nil hides the
// search; actions may be nil.
func Toolbar(c *ui.Context, title string, count int, query *ui.Signal[string], placeholder string, actions func()) {
	ui.Row().Key("toolbar").Style(s.MinHeight(32), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Align(s.Baseline), s.Gap(6), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true))
			if count >= 0 {
				Tag(c, strconv.Itoa(count)).Key("count").Style(s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
			}
		})
		if query != nil {
			ui.SearchField(query).Placeholder(placeholder).Element.Key("search").Label(placeholder).Style(s.Width(220))
		}
		if actions != nil {
			ui.Row().Style(s.Shrink(0), s.Gap(8)).Children(actions)
		}
	})
}
