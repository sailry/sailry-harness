//go:build mygo1

package kit

import (
	"math/rand/v2"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// BotAvatarPicker edits the caller's draft, leaving the panel open between choices.
func BotAvatarPicker(c *ui.Context, key any, avatar *ui.Signal[string], o BotAvatarPickerProps) ui.Element {
	shown := func() string {
		if id := avatar.Get(); id != "" {
			return id
		}
		return o.Default
	}
	return avatarTrigger(c, key, o.Label, o.Disabled, func(b ui.Element, open *ui.Signal[bool]) {
		b.Style(s.Align(s.Center), s.Justify(s.Center), ui.Animate(&controlHover), s.Dynamic(func() s.Attr {
			if o.Disabled {
				return s.Attr{}
			}
			ring := s.Of(s.BorderWidth(2), s.BorderColor(theme.Of(c).Primary.Alpha(0.65)))
			if open.Get() {
				return ring
			}
			return s.Hover(ring)
		}))
		ui.DynamicOn(shown, func(id string) { BotAvatar(c, id, pickerTrigger) })
	}, func(_ *ui.Signal[bool]) {
		shapes := slices.DeleteFunc(slices.Clone(BotAvatarShapes()), func(s string) bool { return s == "spark" })
		colors := slices.DeleteFunc(slices.Clone(BotAvatarColors()), func(s string) bool { return s == "silver" })
		currentShape := func() string { shape, _, _ := resolveBotAvatarSpec(shown()); return shape }
		currentColor := func() string {
			_, color, _ := resolveBotAvatarSpec(shown())
			if color == "" {
				return protocol.BotAvatarDefaultColor
			}
			return color
		}
		const width = botPickerColumns*botPickerShape + (botPickerColumns-1)*pickerGap
		ui.Column().Key("bot-avatars").Style(s.Width(width), s.Gap(10)).Children(func() {
			ui.Row().Key("head").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(o.Label).Style(s.FontSize(RowFont), s.SingleLine(true), s.Grow(1))
				IconButton(c, icons.Shuffle, o.Shuffle, 28, false).Key("shuffle").OnClick(func() {
					shape := shapes[rand.IntN(len(shapes))]
					color := protocol.BotAvatarDefaultColor
					if rand.IntN(2) == 1 {
						color = colors[rand.IntN(len(colors))]
					}
					avatar.Set(BotAvatarID(shape, color))
				})
			})
			ui.Box().Key("shapes").Style(s.Columns(s.Repeat(botPickerColumns, s.Fr(1))), s.Gap(pickerGap), s.Width(s.Fill)).FocusGroup(ui.Horizontal).Children(func() {
				botShapeCell(c, "none", o.None, func() bool { return avatar.Get() == "" }, func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Size(botPickerShape), s.Radius(10), s.Dynamic(func() s.Attr {
						p := theme.Of(c)
						return s.Of(s.Background(p.Muted), s.BorderWidth(1), s.BorderColor(p.Border))
					}))
					BotAvatar(c, o.Default, botPickerShape-10)
				}, func() { avatar.Set("") })
				for _, shape := range shapes {
					label := shape
					if preset, ok := runeglowPresets[shape]; ok {
						label = preset.Label
					}
					botShapeCell(c, shape, label, func() bool { return avatar.Get() != "" && currentShape() == shape }, func() {
						ui.DynamicOn(currentColor, func(color string) { BotAvatar(c, BotAvatarID(shape, color), botPickerShape-4) })
					}, func() { avatar.Set(BotAvatarID(shape, currentColor())) })
				}
			})
			ui.Row().Key("colors").Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				swatch := func(key, label, color string) {
					selected := func() bool { return currentColor() == key }
					b := ui.ButtonBase().Key(key).Label(label).AccessSelected(selected).Style(s.Size(20), s.Radius(10), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
						p := theme.Of(c)
						width, edge := float32(1), p.Border
						if selected() {
							width, edge = 2, p.Foreground
						}
						return s.Of(s.Background(resolveRuneglowColor(currentShape(), color)), s.BorderWidth(width), s.BorderColor(edge))
					})).OnClick(func() { avatar.Set(BotAvatarID(currentShape(), key)) })
					Tooltip(c, b, label)
				}
				swatch(protocol.BotAvatarDefaultColor, o.None, "")
				for _, color := range colors {
					swatch(color, color, color)
				}
			})
		})
	})
}

func botShapeCell(c *ui.Context, key, name string, selected func() bool, draw, choose func()) {
	b := ui.ButtonBase().Key(key).Label(name).Style(s.Size(botPickerShape), s.Radius(10), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center)).AccessSelected(selected)
	Tooltip(c, b, name)
	b.Children(func() {
		draw()
		pickerRing(c, b, selected, botPickerShape, 2, 12)
		ui.Show(selected, func() {
			ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Right(-3), s.Bottom(-3), s.Size(15), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
				p := theme.Of(c)
				return s.Of(s.Background(p.Primary), s.BorderWidth(2), s.BorderColor(p.Floating()), s.TextColor(p.PrimaryForeground))
			})).Children(func() { ui.Icon(icons.Check).Style(s.FontSize(8)) })
		})
	}).OnClick(choose)
}
