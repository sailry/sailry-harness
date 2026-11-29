package kit

import (
	"math/rand/v2"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The bot avatar picker: a moving preview over the shapes, botPickerShape
// across and botPickerColumns to a row, and a row of color swatches.
const (
	botPickerShape   = 44
	botPickerColumns = 8
	botPickerSwatch  = 24
	botPickerPreview = 72
)

// BotAvatarPickerProps is what a BotAvatarPicker shows. Default is the
// avatar "" stands for, which the preview draws and a first choice of
// shape or color starts from; the labels are localized by the caller.
type BotAvatarPickerProps struct {
	Label    string // the trigger's accessible name, as "Avatar"
	None     string // the default choice, as "Default"
	Shuffle  string // the button that picks a shape and a color at random
	Default  string
	Disabled bool
}

var pickerShapes = BotAvatarShapes()
var pickerColors = BotAvatarColors()

type botPickerState struct{ open bool }

// BotAvatarPicker is a Bot editor's avatar button: the avatar as it looks
// now with a pencil badge, opening a popover with a moving preview, the
// shapes and the colors. Choosing a shape or a color sets *avatar and
// keeps the popover open to choose the other; Default sets "".
func BotAvatarPicker(c *ui.Context, key any, avatar *string, o BotAvatarPickerProps) ui.Element {
	p := theme.Of(c)
	holder := ui.Row(c.Key(key)).Padding(0, 4, 4, 0)
	st := ui.Local(holder, "bot-picker", func() botPickerState { return botPickerState{} })
	shown := func() string {
		if *avatar == "" {
			return o.Default
		}
		return *avatar
	}
	holder.Children(func() {
		b := ui.ButtonBase(c.Key("trigger")).Label(o.Label).Disabled(o.Disabled).HasPopup(ui.PopupDialog).Expanded(st.open)
		b.Size(pickerTrigger, pickerTrigger).Radius(pickerTrigger / 2).Cursor(ui.CursorPointer)
		if b.IsDisabled() {
			b.Opacity(0.5)
		}
		b.Children(func() {
			botPickerPortrait(c, shown(), pickerTrigger, BotStill)
			ui.Box(c).Absolute().Right(-4).Bottom(-4).Size(18, 18).Radius(9).Center().
				Background(p.Floating()).Border(1, p.Border).TextColor(p.MutedForeground).Children(func() {
				ui.Icon(c, icons.Pencil).FontSize(10)
			})
		}).OnClick(func() { st.open = !st.open })
		panel := Popover(c, b, &st.open, func() { botPickerChoices(c, avatar, shown(), o) })
		if panel != (ui.Element{}) {
			panel.AttachTo(b, ui.AnchorBottomStart, ui.AnchorTopStart).Padding(12)
		}
	})
	return holder
}

// A saved legacy face remains visible until the user chooses a Bot portrait.
func botPickerPortrait(c *ui.Context, avatar string, size float32, motion BotMotion) {
	if _, _, ok := ParseBotAvatar(avatar); !ok {
		if _, drawn := Avatar(c, avatar, size); drawn {
			return
		}
	}
	BotAvatarMoving(c, avatar, size, motion)
}

func botPickerChoices(c *ui.Context, avatar *string, shown string, o BotAvatarPickerProps) {
	p := theme.Of(c)
	shape, color, _ := ParseBotAvatar(shown)
	if shape == "" {
		shape, color, _ = ParseBotAvatar(BotAvatarFor(shown))
	}
	width := float32(botPickerColumns*botPickerShape + (botPickerColumns-1)*pickerGap)
	ui.Column(c.Key("bot-avatars")).Width(width).Gap(12).Children(func() {
		ui.Row(c.Key("head")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("preview")).Size(botPickerPreview+16, botPickerPreview+16).Radius(16).Center().
				Background(p.Muted).Children(func() {
				botPickerPortrait(c, shown, botPickerPreview, BotIdle)
			})
			ui.Column(c.Key("actions")).Grow(1).Gap(8).Children(func() {
				none := Ghost(c.Key("none"), o.None, false).FillWidth().Height(32).PaddingX(8).Gap(8).Justify(ui.Start).AccessSelected(*avatar == "")
				if *avatar == "" {
					none.Background(p.Selected())
				}
				none.Children(func() {
					BotAvatar(c, o.Default, 20)
					ui.Text(c, o.None).FontSize(14).SingleLine()
				}).OnClick(func() { *avatar = "" })
				shuffle := Ghost(c.Key("shuffle"), o.Shuffle, false).FillWidth().Height(32).PaddingX(8).Gap(8).Justify(ui.Start)
				shuffle.Children(func() {
					ui.Icon(c, icons.Shuffle).FontSize(16).TextColor(p.MutedForeground)
					ui.Text(c, o.Shuffle).FontSize(14).SingleLine()
				}).OnClick(func() {
					*avatar = BotAvatarID(pickerShapes[rand.IntN(len(pickerShapes))], pickerColors[rand.IntN(len(pickerColors))])
				})
			})
		})
		ui.Grid(c.Key("shapes")).Columns(botPickerColumns).Gap(pickerGap).FillWidth().FocusGroup(ui.Horizontal).Children(func() {
			for _, name := range pickerShapes {
				selected := name == shape
				b := ui.ButtonBase(c.Key(name)).Label(botTitle(name)).Size(botPickerShape, botPickerShape).Radius(10).
					Cursor(ui.CursorPointer).AccessSelected(selected).Center()
				switch {
				case selected:
					b.Background(p.Selected()).Border(2, p.Primary)
				case b.Hovered():
					b.Background(p.Hover)
				}
				b.Children(func() {
					BotAvatar(c, BotAvatarID(name, color), botPickerShape-10)
				}).OnClick(func() { *avatar = BotAvatarID(name, color) })
			}
		})
		ui.Row(c.Key("colors")).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).FocusGroup(ui.Horizontal).Children(func() {
			for _, name := range pickerColors {
				selected := name == color
				b := ui.ButtonBase(c.Key(name)).Label(botTitle(name)).Size(botPickerSwatch+6, botPickerSwatch+6).
					Radius((botPickerSwatch + 6) / 2).Cursor(ui.CursorPointer).AccessSelected(selected).Center()
				if selected {
					b.Border(2, p.Foreground)
				} else if b.Hovered() {
					b.Border(2, p.Foreground.Alpha(0.3))
				}
				b.Children(func() {
					ui.Box(c).Size(botPickerSwatch-4, botPickerSwatch-4).Radius((botPickerSwatch - 4) / 2).Background(ui.Hex(botColors[name]))
				}).OnClick(func() { *avatar = BotAvatarID(shape, name) })
			}
		})
	})
}

// botTitle is a shape's or color's accessible name: Runeglow's names,
// capitalized.
func botTitle(name string) string {
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
