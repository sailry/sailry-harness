package kit

import (
	"math/rand/v2"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	botPickerShape   = 38
	botPickerColumns = 7
)

// BotAvatarPickerProps is what a BotAvatarPicker shows. Default is the
// avatar "" stands for, which the preview draws and a first choice of
// portrait starts from; the labels are localized by the caller.
type BotAvatarPickerProps struct {
	Label    string // the trigger's accessible name, as "Avatar"
	None     string // the default choice, as "Default"
	Shuffle  string // the button that picks a random shape & color
	Default  string
	Disabled bool
}

type botPickerState struct{ open bool }

// BotAvatarPicker opens the Runeglow Flat shape + color customizer and edits the caller-owned draft.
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
		b.Size(pickerTrigger, pickerTrigger).Radius(BotAvatarRadius(pickerTrigger)).Cursor(ui.CursorPointer).Center().Transition(controlHover)
		if !b.IsDisabled() && (st.open || b.Hovered()) {
			b.Border(2, p.Primary.Alpha(0.65))
		}
		if b.IsDisabled() {
			b.Opacity(0.5)
		}
		b.Children(func() {
			botPickerPortrait(c, shown(), pickerTrigger)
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

func botPickerPortrait(c *ui.Context, avatar string, size float32) {
	if !protocol.ValidBotAvatar(avatar) {
		if _, drawn := Avatar(c, avatar, size); drawn {
			return
		}
	}
	BotAvatar(c, avatar, size)
}

func botPickerChoices(c *ui.Context, avatar *string, shown string, o BotAvatarPickerProps) {
	p := theme.Of(c)
	allShapes := BotAvatarShapes()
	shapes := make([]string, 0, len(allShapes))
	for _, s := range allShapes {
		if s == "spark" {
			continue
		}
		shapes = append(shapes, s)
	}
	allColors := BotAvatarColors()
	colors := make([]string, 0, len(allColors))
	for _, col := range allColors {
		if col == "silver" {
			continue
		}
		colors = append(colors, col)
	}
	width := float32(botPickerColumns*botPickerShape + (botPickerColumns-1)*pickerGap)

	curShape, curColor, _ := resolveBotAvatarSpec(shown)
	colorKey := curColor
	if colorKey == "" {
		colorKey = protocol.BotAvatarDefaultColor
	}

	cell := func(key, name string, selected bool, draw func(), choose func()) {
		b := ui.ButtonBase(c.Key(key)).Label(name).Size(botPickerShape, botPickerShape).Radius(10).
			Cursor(ui.CursorPointer).AccessSelected(selected).Center()
		Tooltip(c, b, name)
		ring := pickerRing(c, b, selected)
		b.Children(func() {
			draw()
			if ring != (ui.Color{}) {
				ui.Box(c).Absolute().Top(-2).Left(-2).Size(botPickerShape+4, botPickerShape+4).Radius(12).Border(2, ring)
			}
			if selected {
				ui.Box(c).Absolute().Right(-3).Bottom(-3).Size(15, 15).Radius(8).Center().
					Background(p.Primary).Border(2, p.Floating()).TextColor(p.PrimaryForeground).Children(func() {
					ui.Icon(c, icons.Check).FontSize(8)
				})
			}
		}).OnClick(choose)
	}

	ui.Column(c.Key("bot-avatars")).Width(width).Gap(10).Children(func() {
		ui.Row(c.Key("head")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, o.Label).FontSize(RowFont).SingleLine().Grow(1)
			IconButton(c.Key("shuffle"), icons.Shuffle, o.Shuffle, 28, false).OnClick(func() {
				s := shapes[rand.IntN(len(shapes))]
				cName := protocol.BotAvatarDefaultColor
				if rand.IntN(2) == 1 {
					cName = colors[rand.IntN(len(colors))]
				}
				*avatar = BotAvatarID(s, cName)
			})
		})
		// Shape grid: Default + all 21 Runeglow Flat shapes.
		ui.Grid(c.Key("shapes")).Columns(botPickerColumns).Gap(pickerGap).FillWidth().FocusGroup(ui.Horizontal).Children(func() {
			cell("none", o.None, *avatar == "", func() {
				ui.Box(c).Absolute().Top(0).Left(0).Size(botPickerShape, botPickerShape).Radius(10).
					Background(p.Muted).Border(1, p.Border)
				BotAvatar(c, o.Default, botPickerShape-10)
			}, func() { *avatar = "" })
			for _, shape := range shapes {
				s := shape
				label := s
				if pr, ok := runeglowPresets[s]; ok {
					label = pr.Label
				}
				id := BotAvatarID(s, colorKey)
				cell(s, label, *avatar != "" && curShape == s, func() {
					BotAvatar(c, id, botPickerShape-4)
				}, func() { *avatar = id })
			}
		})
		// Color swatches: Preset Default + 12 named colors.
		ui.Row(c.Key("colors")).FillWidth().Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			swatch := func(key, label string, fill ui.Color, selected bool, choose func()) {
				b := ui.ButtonBase(c.Key(key)).Label(label).Size(20, 20).Radius(10).Cursor(ui.CursorPointer).
					AccessSelected(selected).Center().Background(fill)
				Tooltip(c, b, label)
				if selected {
					b.Border(2, p.Foreground)
				} else {
					b.Border(1, p.Border)
				}
				b.OnClick(choose)
			}
			presetFill := resolveRuneglowColor(curShape, "")
			swatch(protocol.BotAvatarDefaultColor, o.None, presetFill, colorKey == protocol.BotAvatarDefaultColor, func() {
				*avatar = BotAvatarID(curShape, protocol.BotAvatarDefaultColor)
			})
			for _, col := range colors {
				colName := col
				swatch(colName, colName, resolveRuneglowColor(curShape, colName), colorKey == colName, func() {
					*avatar = BotAvatarID(curShape, colName)
				})
			}
		})
	})
}
