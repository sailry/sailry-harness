package viewapi

import (
	"github.com/egoist/mygo/ui"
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
		kit.ResourceCard(c, "result", card.Title, card.Detail, nil, card.Open, nil)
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
