package viewapi

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// ActionCard projects a tool's structured result. Products resolve and
// authorize any preview and Open actions; the renderer never reads a path.
type ActionCard struct {
	// Body optionally renders the owning module's current projection in place
	// of the static fields. It runs on the UI thread only while the turn is drawn.
	Body          func(*ui.Context)
	Title, Detail string
	Open          func()
	Chips         ChipStrip
	Media         MediaGrid
	// Icon, when set, leads the card in a tile tinted by the title: what
	// kind of product it is, as a document, a table or a web page.
	Icon *ui.SVG
	// ID names the card among the window's, for its menu; it is needed
	// only with Actions.
	ID string
	// Actions, when given, fill a "more" menu at the card's end, in order:
	// what the product's module offers on it, such as export or showing it
	// in the asset library.
	Actions []CardAction
}

// CardAction is an item of an ActionCard's menu.
type CardAction struct {
	Label    string
	Icon     *ui.SVG
	Disabled bool
	Run      func()
}

type ChipStrip []string
type MediaGrid []MediaTile
type MediaTile struct {
	Title   string
	Preview ui.ImageSource
	Open    func()
}

func (card ActionCard) Render(c *ui.Context) {
	if card.Body != nil {
		card.Body(c)
		return
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(6).Children(func() {
		var tile func()
		if card.Icon != nil {
			tile = func() { kit.Tile(c, card.Title, card.Icon) }
		}
		var actions func(bool)
		if len(card.Actions) > 0 {
			actions = func(bool) {
				kit.MenuButton(c.Key("menu"), "action-card-"+card.ID, func(b ui.Element) {
					kit.IconLook(c, b, icons.Ellipsis, i18n.T(c, "more"), "", 28, false)
				}, func(m *kit.Menu) {
					for _, a := range card.Actions {
						if m.Item(a.Label).Icon(a.Icon).Disabled(a.Disabled || a.Run == nil).Chosen() {
							a.Run()
						}
					}
				})
			}
		}
		kit.ResourceCard(c, "result", card.Title, card.Detail, tile, card.Open, actions)
		if len(card.Chips) > 0 {
			ui.Row(c.Key("chips")).Wrap().Gap(4).Children(func() {
				for i, chip := range card.Chips {
					kit.Tag(c.Key(i), chip)
				}
			})
		}
		if len(card.Media) > 0 {
			kit.Grid(c.Key("media"), func() {
				for i, media := range card.Media {
					ui.Column(c.Key(i)).MinWidth(0).Gap(4).Children(func() {
						if media.Preview != nil {
							kit.Image(c, media.Preview, kit.ImageProps{Width: 96, Height: 72, Alt: media.Title, OnOpen: media.Open})
						}
						if media.Open != nil {
							kit.Secondary(c.Key("open"), media.Title).OnClick(media.Open)
						} else {
							ui.Text(c, media.Title).SingleLine()
						}
					})
				}
			})
		}
	})
}
