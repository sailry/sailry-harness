package welcome

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

const fanHeight = 106

func hoverProgress(e ui.Element, duration time.Duration) float32 {
	target := float32(0)
	if e.Hovered() || e.FocusVisible() {
		target = 1
	}
	return e.AnimateTo("hover", target, ui.Animation{Duration: duration, Ease: ui.CubicBezier(.2, .7, .2, 1)})
}

func fan(c *ui.Context, width float32, cards []Card) {
	if width < 82*float32(len(cards)) {
		ui.ScrollHorizontal(c).FillWidth().Scrollbars(false).Height(fanHeight).Children(func() {
			drawCards(c, 100*float32(len(cards)), cards)
		})
		return
	}
	drawCards(c, width, cards)
}

func drawCards(c *ui.Context, width float32, cards []Card) {
	p := theme.Of(c)
	// Keep the cards light enough for dark lettering in either appearance.
	ink, paper := p.Foreground, p.Floating()
	if p.Dark {
		ink, paper = p.Background, p.Foreground
	}
	tint := [...]float32{.24, .31, .51, .46, .35}
	step := min(float32(160), width*.91/float32(len(cards)))
	size := step * 1.08
	// Reserve room above the fan for the raised card. The bottom clip sits
	// flush against the input, so a hidden card never captures editor clicks.
	ui.Box(c.Key("fan")).Size(width, fanHeight).Shrink(0).Clip().Children(func() {
		for i, card := range cards {
			offset := float32(i) - float32(len(cards)-1)/2
			// The title starts below the top corners, and the fan clips
			// the bottom before the artwork reaches the lower corners.
			// A second clip per rotated card would require a pixel mask
			// on every frame of a sidebar resize.
			tile := ui.Column(c.Key(card.ID)).Absolute().Width(size).Height(131).Radius(min(16, size*.13)).
				Left(width/2 + step*offset - size/2).AlignItems(ui.Center).
				Role(ui.RoleButton).Label(card.Label).Cursor(ui.CursorPointer).OnClick(card.Run)
			progress := hoverProgress(tile, 300*time.Millisecond)
			if tile.Hovered() || tile.FocusVisible() {
				tile.ZIndex(3)
			}
			dy, angle := float32(5), max(-9, min(9, offset*4))
			switch offset {
			case -2:
				dy, angle = 16, -9
				tile.TransformOrigin(1, 1)
			case 0:
				dy = 0
			case 2:
				dy, angle = 16, 9
				tile.TransformOrigin(0, 1)
			}
			tile.Top(1 + (dy+14)*(1-progress)).Rotate(angle * (1 - progress))
			// Built-in schemes share the chart series. Blend in the active
			// accent without losing the distinction between starter actions.
			wash := tint[i%len(tint)]
			if !p.Dark {
				wash = .5 + wash/2
			}
			base := p.Series(i).Mix(p.Primary, .16).Mix(paper, wash)
			tile.LinearGradient(ui.LinearGradient{Angle: 130, Stops: []ui.GradientStop{
				{At: 0, Color: base.Mix(paper, .22)}, {At: .62, Color: base}, {At: 1, Color: base},
			}}).Padding(16, 3, 0, 3).Children(func() {
				ui.Text(c, card.Label).FontSize(controls.RowFont).TextColor(ink).SingleLine().Ellipsis("…").FillWidth().TextAlign(ui.Center)
				if card.Artwork != nil {
					ui.Icon(c, card.Artwork).Absolute().Top(38).Left(0).Size(size, min(84, size*.6)).TextColor(ink.Alpha(.62)).PassThrough()
				}
			})
		}
	})
}
