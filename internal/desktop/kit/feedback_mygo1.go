//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Details shows selectable Markdown in a dialog up to 560 wide and 80% of
// the window high. The caller owns a distinct open signal for each dialog.
func Details(c *ui.Context, open *ui.Signal[bool], title, subtitle, detail string) {
	size := c.Size()
	Dialog(c, open, func(panel ui.Element) {
		panel.Key(open).Label(title).Style(s.Dynamic(func() s.Attr {
			room := size.Get()
			return s.Of(s.Width(min(560, max(room.Width-48, 0))), s.MaxHeight(room.Height*0.8))
		}))
		ui.Text(title).Style(s.FontSize(DialogTitleFont), s.TextColor(func() s.Color { return theme.Of(c).PopoverForeground }), s.PaddingEnd(24))
		ui.ScrollView().Key("detail").Style(s.Grow(1), s.Shrink(1), s.Gap(12)).Children(func() {
			if subtitle != "" {
				ui.Text(subtitle).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
			}
			Markdown(c, detail, MarkdownProps{})
		})
	})
}
