//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// StripTabHeight is the height of a strip's tab.
const StripTabHeight = 28

// StripTabTextPadding keeps italic glyphs clear of the title's clipping edge.
const StripTabTextPadding = 4

// StripTab is the button of a tab in a strip of closable tabs, the right
// panel's and a package page's alike: 28 DIPs high and at most width wide,
// the active one in tab_active and a hovered one in accent. Its padding is
// even, so a divider stands midway between two tabs' text. It reports
// whether the pointer is over it; StripTabBody fills it.
func StripTab(c *ui.Context, key any, label string, active bool, width float32) (ui.Element, ui.Reader[bool]) {
	return stripTab(c, key, label, active, func() float32 { return width })
}

func stripTab(c *ui.Context, key any, label string, active bool, width func() float32) (ui.Element, ui.Reader[bool]) {
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key(key).Label(label).OnHover(hovered.Set).Style(
		s.Height(StripTabHeight), s.MaxWidth(width), s.PaddingX(8), s.Gap(6), s.Justify(s.Start),
		s.Cursor(s.CursorPointer), ui.Animate(&controlHover), s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			if active {
				return s.Of(s.Radius(p.Radius), s.Background(p.TabActive), s.TextColor(p.TabActiveText))
			}
			return s.Of(s.Radius(p.Radius), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.Hover(s.Background(p.Hover), s.TextColor(p.Foreground)))
		}))
	if active {
		b.AccessSelected(true)
		b.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	return b, hovered
}

// StripTabBody keeps the resource icon on the left and activity on the right.
func StripTabBody(c *ui.Context, b ui.Element, icon *ui.SVG, label string, active bool, hovered ui.Reader[bool], busy bool, closeLabel string, close func()) ui.Element {
	var status func()
	if busy {
		status = func() { Busy(c) }
	}
	return StripTabBodyWith(c, b, icon, status, label, hovered, closeLabel, close)
}

// StripTabBodyWith reserves space only for visible status. Close floats
// above the trailing edge on hover or keyboard focus.
func StripTabBodyWith(c *ui.Context, b ui.Element, icon *ui.SVG, status func(), label string, hovered ui.Reader[bool], closeLabel string, close func()) ui.Element {
	return b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.FontSize(IconFont), s.Shrink(0))
		}
		ui.Row().Key("title").Style(s.Shrink(1), s.MinWidth(0), s.PaddingEnd(StripTabTextPadding), s.Overflow(s.ClipX)).Children(func() {
			ui.Text(label).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
		})
		var reveal func() bool
		if close != nil {
			x := IconButton(c, icons.Close, closeLabel, 20, false).Key("close").OnClick(close).Style(s.Position(s.Absolute), s.Right(4), s.Top((StripTabHeight-20)/2), s.ZIndex(1))
			reveal = func() bool { return hovered.Get() || x.FocusVisible() }
			x.Style(s.When(func() bool { return !reveal() }, s.Opacity(0)))
			if status == nil {
				x.Style(s.Dynamic(func() s.Attr {
					p := theme.Of(c)
					fill := p.Floating()
					return s.Of(s.Background(fill), s.Hover(s.Background(p.Hover.Over(fill))))
				}))
			}
		}
		if status != nil {
			slot := ui.Box().Key("status").Style(s.Size(IconFont), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(status)
			if reveal != nil {
				slot.Style(s.When(reveal, s.Opacity(0)))
			}
		}
	})
}

// StripDivider is the short line between two strip tabs, as high as the
// title band's dividers. It is the secondary text dimmed: the border tokens
// vanish between tabs on a translucent band.
func StripDivider(c *ui.Context, key any) {
	ui.Box().Key(key).Style(s.Width(1), s.Height(16), s.Radius(0.5), s.Shrink(0), s.Background(func() s.Color { return theme.Of(c).WorkspaceBorder() })).PassThrough(true)
}

// StripGap is the room on each side of a strip's divider.
const StripGap = 8
