package kit

import (
	"math/rand/v2"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/portraits"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A still preview above the complete collection of animal portraits.
const (
	botPickerShape   = 44
	botPickerColumns = 8
	botPickerPreview = 72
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

func botPickerChoices(c *ui.Context, avatar *string, shown string, o BotAvatarPickerProps) {
	p := theme.Of(c)
	width := float32(botPickerColumns*botPickerShape + (botPickerColumns-1)*pickerGap)
	ui.Column(c.Key("bot-avatars")).Width(width).Gap(12).Children(func() {
		ui.Row(c.Key("head")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("preview")).Size(botPickerPreview+16, botPickerPreview+16).Radius(16).Center().
				Background(p.Muted).Children(func() {
				botPickerPortrait(c, shown, botPickerPreview)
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
					*avatar = pickerPresets[rand.IntN(len(pickerPresets))].ID
				})
			})
		})
		selectedID := shown
		if preset, ok := portraits.Lookup(shown); ok {
			selectedID = preset.ID
		}
		ui.Grid(c.Key("presets")).Columns(botPickerColumns).Gap(pickerGap).FillWidth().FocusGroup(ui.Horizontal).Children(func() {
			for _, preset := range pickerPresets {
				selected := preset.ID == selectedID
				b := ui.ButtonBase(c.Key(preset.ID)).Label(preset.Name).Size(botPickerShape, botPickerShape).Radius(10).
					Cursor(ui.CursorPointer).AccessSelected(selected).Center()
				switch {
				case selected:
					b.Background(p.Selected()).Border(2, p.Primary)
				case b.Hovered():
					b.Background(p.Hover)
				}
				b.Children(func() {
					BotAvatar(c, preset.ID, botPickerShape-10)
				}).OnClick(func() { *avatar = preset.ID })
			}
		})
	})
}
