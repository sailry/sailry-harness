//go:build !mygo1

package kit

import (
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
func StripTab(c *ui.Context, key any, label string, active bool, width float32) (ui.Element, bool) {
	return stripTab(c, key, label, active, true, width)
}

func stripTab(c *ui.Context, key any, label string, active, reveal bool, width float32) (ui.Element, bool) {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(StripTabHeight).MaxWidth(width).
		PaddingX(8).Gap(6).Justify(ui.Start).Radius(p.Radius).Cursor(ui.CursorPointer).TextColor(p.MutedForeground).Transition(controlHover)
	hovered := b.Hovered()
	switch {
	case active:
		b.Background(p.TabActive).TextColor(p.TabActiveText).AccessSelected(true)
		if reveal {
			b.ScrollIntoView()
		}
	case hovered:
		b.Background(p.Hover).TextColor(p.Foreground)
	}
	return b, hovered
}

// StripTabBody keeps the resource icon on the left and activity on the right.
func StripTabBody(c *ui.Context, b ui.Element, icon *ui.SVG, label string, active, hovered, busy bool, closeLabel string, close func()) ui.Element {
	var status func()
	if busy {
		status = func() { Busy(c) }
	}
	return StripTabBodyWith(c, b, icon, status, label, hovered, closeLabel, close)
}

// StripTabBodyWith reserves space only for visible status. Close floats
// above the trailing edge on hover or keyboard focus.
func StripTabBodyWith(c *ui.Context, b ui.Element, icon *ui.SVG, status func(), label string, hovered bool, closeLabel string, close func()) ui.Element {
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(IconFont).Shrink(0)
		}
		ui.Row(c.Key("title")).Shrink(1).MinWidth(0).PaddingEnd(StripTabTextPadding).ClipX().Children(func() {
			ui.Text(c, label).FontSize(RowFont).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
		})
		var reveal bool
		if close != nil {
			x := IconButton(c.Key("close"), icons.Close, closeLabel, 20, false).OnClick(close).
				Absolute().Right(4).Top((StripTabHeight - 20) / 2).ZIndex(1)
			reveal = hovered || x.FocusVisible()
			if !reveal {
				x.Opacity(0)
			} else if status == nil {
				p := theme.Of(c)
				fill := p.Floating()
				if x.Hovered() {
					fill = p.Hover.Over(fill)
				}
				x.Background(fill)
			}
		}
		if status != nil {
			slot := ui.Box(c.Key("status")).Size(IconFont, IconFont).Shrink(0).Center().PassThrough().Children(status)
			if reveal {
				slot.Opacity(0)
			}
		}
	})
}

// StripDivider is the short line between two strip tabs, as high as the
// title band's dividers. It is the secondary text dimmed: the border tokens
// vanish between tabs on a translucent band.
func StripDivider(c *ui.Context, key any) {
	ui.Box(c.Key(key)).Size(1, 16).Radius(0.5).Shrink(0).Background(theme.Of(c).WorkspaceBorder()).PassThrough()
}

// StripGap is the room on each side of a strip's divider.
const StripGap = 8
