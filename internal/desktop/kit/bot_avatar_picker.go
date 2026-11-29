package kit

import (
	"math/rand/v2"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/portraits"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The complete collection of animal portraits, Default first, in round
// cells botPickerShape across, botPickerColumns to a row.
const (
	botPickerShape   = 40
	botPickerColumns = 7
)

// BotAvatarPickerProps is what a BotAvatarPicker shows. Default is the
// avatar "" stands for, which the preview draws and a first choice of
// portrait starts from; the labels are localized by the caller.
type BotAvatarPickerProps struct {
	Label    string // the trigger's accessible name, as "Avatar"
	None     string // the default choice, as "Default"
	Shuffle  string // the button that picks a random portrait
	Default  string
	Disabled bool
}

var pickerPresets = portraits.Choices()

type botPickerState struct{ open bool }

// BotAvatarPicker opens the gallery and edits the caller-owned draft.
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
		b.Size(pickerTrigger, pickerTrigger).Radius(BotAvatarRadius(pickerTrigger)).Cursor(ui.CursorPointer)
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

// A saved legacy face remains visible until the user chooses a Bot portrait.
func botPickerPortrait(c *ui.Context, avatar string, size float32) {
	if !protocol.ValidBotAvatar(avatar) {
		if _, drawn := Avatar(c, avatar, size); drawn {
			return
		}
	}
	BotAvatar(c, avatar, size)
}

// botPickerChoices is the popover: the field's name with Shuffle at its
// end over one grid of round cells, Default first, then every portrait.
// The chosen cell has a ring in the emphasis color with a check on its
// corner, the one under the pointer a faint ring, and each names itself in
// a tooltip.
func botPickerChoices(c *ui.Context, avatar *string, shown string, o BotAvatarPickerProps) {
	p := theme.Of(c)
	width := float32(botPickerColumns*botPickerShape + (botPickerColumns-1)*pickerGap)
	selectedID := shown
	if preset, ok := portraits.Lookup(shown); ok {
		selectedID = preset.ID
	}
	cell := func(key, name string, selected bool, draw func(), choose func()) {
		b := ui.ButtonBase(c.Key(key)).Label(name).Size(botPickerShape, botPickerShape).Radius(botPickerShape / 2).
			Cursor(ui.CursorPointer).AccessSelected(selected).Center()
		Tooltip(c, b, name)
		ring := pickerRing(c, b, selected)
		b.Children(func() {
			draw()
			if ring != (ui.Color{}) {
				// 2 DIP wide, 1 DIP clear of the picture, in the gap.
				ui.Box(c).Absolute().Top(-3).Left(-3).Size(botPickerShape+6, botPickerShape+6).Radius(botPickerShape/2+3).Border(2, ring)
			}
			if selected {
				ui.Box(c).Absolute().Right(-3).Bottom(-3).Size(16, 16).Radius(8).Center().
					Background(p.Primary).Border(2, p.Floating()).TextColor(p.PrimaryForeground).Children(func() {
					ui.Icon(c, icons.Check).FontSize(9)
				})
			}
		}).OnClick(choose)
	}
	ui.Column(c.Key("bot-avatars")).Width(width).Gap(10).Children(func() {
		ui.Row(c.Key("head")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, o.Label).FontSize(14).SingleLine().Grow(1)
			IconButton(c.Key("shuffle"), icons.Shuffle, o.Shuffle, 28, false).OnClick(func() {
				*avatar = pickerPresets[rand.IntN(len(pickerPresets))].ID
			})
		})
		ui.Grid(c.Key("presets")).Columns(botPickerColumns).Gap(pickerGap).FillWidth().FocusGroup(ui.Horizontal).Children(func() {
			// Default: the generated face on a quiet well, a size smaller,
			// so it reads apart from the portrait it may share.
			cell("none", o.None, *avatar == "", func() {
				ui.Box(c).Absolute().Top(0).Left(0).Size(botPickerShape, botPickerShape).Radius(botPickerShape/2).
					Background(p.Muted).Border(1, p.Border)
				BotAvatar(c, o.Default, botPickerShape-12)
			}, func() { *avatar = "" })
			for _, preset := range pickerPresets {
				cell(preset.ID, preset.Name, *avatar != "" && preset.ID == selectedID, func() {
					BotAvatar(c, preset.ID, botPickerShape)
				}, func() { *avatar = preset.ID })
			}
		})
	})
}
