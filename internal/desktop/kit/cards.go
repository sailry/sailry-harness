//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Resource cards: plugins, skills, market entries and teams are this card,
// with their own tile, text and actions.

// Grid lays cards out two to a row, 12 apart.
func Grid(c *ui.Context, cards func()) ui.Element {
	return ui.Grid(c).Columns(2).Gap(12).FillWidth().Children(cards)
}

// ResourceCard is a card: a filled box with a 1 DIP border, radius 8,
// padded 16 by 12, holding a summary button (its tile, a semibold title
// and a single line of muted description at 75%) that opens it, and actions
// after it. actions gets whether the pointer is over the card, for the
// actions shown only then; open and actions may be nil.
func ResourceCard(c *ui.Context, key any, title, description string, tile func(), open func(), actions func(hovered bool)) {
	p := theme.Of(c)
	card := CardSurface(c, ui.Row(c.Key(key)).MinWidth(0).Gap(12).Padding(12, 16).Radius(p.RadiusLg).Border(1, p.Border).Transition(controlHover))
	hovered := card.Hovered() || card.FocusWithin()
	if hovered && open != nil {
		card.Background(p.Hover).Border(1, p.Foreground.Alpha(0.16))
	}
	card.Children(func() {
		b := ui.ButtonBase(c.Key("summary")).Label(title).Grow(1).Shrink(1).MinWidth(0).Gap(12).Justify(ui.Start)
		if open != nil {
			b.Cursor(ui.CursorPointer).OnClick(open)
		}
		b.Children(func() {
			if tile != nil {
				ui.Row(c).Shrink(0).Children(tile)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(TitleGap).Children(func() {
				ui.Text(c, title).FontSize(RowFont).SingleLine().TextColor(p.SurfaceForeground)
				ui.Text(c, description).FontSize(CaptionFont).SingleLine().Ellipsis("…").TextColor(p.Description())
			})
		})
		if actions != nil {
			ui.Row(c).Shrink(0).Gap(8).Children(func() { actions(hovered) })
		}
	})
}
