//go:build mygo1

package welcome

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

var liftEase = ui.CubicBezier(.2, .7, .2, 1)
var cardLift = ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 300 * time.Millisecond, Ease: liftEase}})

func fan(c *ui.Context, width func() float32, cards []Card) {
	count := float32(len(cards))
	ui.DynamicOn(func() bool { return width() < 82*count }, func(narrow bool) {
		if narrow {
			ui.Row().Style(s.Overflow(s.ScrollX), s.Width(s.Fill), s.MinWidth(0), s.Height(fanHeight), s.Shrink(0)).Scrollbars(false).Children(func() {
				drawCards(c, func() float32 { return 100 * count }, cards)
			})
			return
		}
		drawCards(c, width, cards)
	})
}

func drawCards(c *ui.Context, width func() float32, cards []Card) {
	ink := func() s.Color {
		p := theme.Of(c)
		if p.Dark {
			return p.Background
		}
		return p.Foreground
	}
	step := ui.NewMemo(func() float32 { return min(160, width()*.91/float32(len(cards))) })
	size := func() float32 { return step.Get() * 1.08 }
	// Clip the fan once, not each rotated card. Overhang below this edge
	// belongs to the composer and must never receive a starter click.
	ui.Box().Key("fan").Style(s.Width(width), s.Height(fanHeight), s.Shrink(0), s.Overflow(s.Clip)).Children(func() {
		for i, card := range cards {
			offset := float32(i) - float32(len(cards)-1)/2
			tile := ui.Column().Key(card.ID).Role(ui.RoleButton).Label(card.Label).Focusable().OnClick(card.Run)
			dy, angle := float32(5), max(-9, min(9, offset*4))
			switch offset {
			case -2:
				dy, angle = 16, -9
				tile.Style(s.Origin(1, 1))
			case 0:
				dy = 0
			case 2:
				dy, angle = 16, 9
				tile.Style(s.Origin(0, 1))
			}
			raised := s.Of(s.ZIndex(3), s.Y(0), s.Rotate(0))
			tile.Style(s.Position(s.Absolute), s.Width(size), s.Height(131), s.Radius(func() float32 { return min(16, size()*.13) }),
				s.Left(func() float32 { return width()/2 + step.Get()*offset - size()/2 }), s.Top(1), s.Align(s.Center), s.Padding(16, 3, 0, 3),
				s.Cursor(s.CursorPointer), s.Y(dy+14), s.Rotate(angle), cardLift, s.Hover(raised), s.FocusVisible(raised),
				s.Dynamic(func() s.Attr { return cardGradient(c, i) }),
			).Children(func() {
				ui.Text(card.Label).Style(s.FontSize(controls.RowFont), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.Width(s.Fill), s.TextAlign(s.Center))
				if card.Artwork != nil {
					ui.Icon(card.Artwork).Style(s.Position(s.Absolute), s.Top(38), s.Left(0), s.Width(size), s.Height(func() float32 { return min(84, size()*.6) }), s.TextColor(func() s.Color { return ink().Alpha(.62) })).PassThrough(true)
				}
			})
		}
	})
}

func cardGradient(c *ui.Context, index int) s.Attr {
	p := theme.Of(c)
	tint := [...]float32{.24, .31, .51, .46, .35}
	wash, paper := tint[index%len(tint)], p.Floating()
	if p.Dark {
		paper = p.Foreground
	} else {
		wash = .5 + wash/2
	}
	base := p.Series(index).Mix(p.Primary, .16).Mix(paper, wash)
	return ui.GradientFill(ui.LinearGradient{Angle: 130, Stops: []ui.GradientStop{
		{At: 0, Color: base.Mix(paper, .22)}, {At: .62, Color: base}, {At: 1, Color: base},
	}})
}
