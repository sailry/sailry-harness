package kit

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The avatar picker's grid: every picture pickerCell across, pickerGap
// apart, pickerColumns to a row, pickerRows rows.
const (
	pickerCell    = 44
	pickerGap     = 8
	pickerColumns = 6
	pickerRows    = 4
	pickerTrigger = 48
)

// AvatarPickerProps is what an AvatarPicker shows. Draw draws an avatar
// identifier (protocol.RoleAvatarSeed) at a size, or the owner's default
// for ""; the labels are localized by the caller.
type AvatarPickerProps struct {
	Label    string // the trigger's accessible name, as "Avatar"
	None     string // the default choice, as "Default"
	Shuffle  string // the button that deals new pictures
	SeedName func(seed string) string
	Draw     func(c *ui.Context, avatar string, size float32) ui.Element
	Disabled bool
}

type avatarPickerState struct {
	open, enter bool
	choices     []string
}

// deal fills the grid with new random avatars after the chosen one, which
// stays first so the grid always shows it.
func (st *avatarPickerState) deal(chosen string) {
	st.choices = st.choices[:0]
	if _, ok := protocol.RoleAvatarSeed(chosen); ok {
		st.choices = append(st.choices, chosen)
	}
	for len(st.choices) < pickerColumns*pickerRows {
		if avatar := icons.RandomAvatar(); !slices.Contains(st.choices, avatar) {
			st.choices = append(st.choices, avatar)
		}
	}
}

// AvatarPicker is an editor's avatar button: the avatar as it looks now
// with a pencil badge, opening a popover of generated pictures to choose
// from, Default and Shuffle over them. Choosing sets *avatar and closes it.
func AvatarPicker(c *ui.Context, key any, avatar *string, o AvatarPickerProps) ui.Element {
	p := theme.Of(c)
	// Room for the badge, which reaches past the picture's corner.
	holder := ui.Row(c.Key(key)).Padding(0, 4, 4, 0)
	st := ui.Local(holder, "picker", func() avatarPickerState { return avatarPickerState{} })
	holder.Children(func() {
		b := ui.ButtonBase(c.Key("trigger")).Label(o.Label).Disabled(o.Disabled).HasPopup(ui.PopupDialog).Expanded(st.open)
		b.Size(pickerTrigger, pickerTrigger).Radius(pickerTrigger / 2).Cursor(ui.CursorPointer)
		if b.IsDisabled() {
			b.Opacity(0.5)
		}
		b.Children(func() {
			o.Draw(c, *avatar, pickerTrigger)
			if ring := pickerRing(c, b, st.open); ring != (ui.Color{}) {
				ui.Box(c).Absolute().Top(0).Left(0).Size(pickerTrigger, pickerTrigger).Radius(pickerTrigger/2).Border(2, ring)
			}
			ui.Box(c).Absolute().Right(-4).Bottom(-4).Size(18, 18).Radius(9).Center().
				Background(p.Floating()).Border(1, p.Border).TextColor(p.MutedForeground).Children(func() {
				ui.Icon(c, icons.Pencil).FontSize(10)
			})
		}).OnClick(func() {
			if st.open, st.enter = !st.open, true; st.open {
				st.deal(*avatar)
			}
		})
		panel := Popover(c, b, &st.open, func() { avatarPickerChoices(c, st, avatar, o) })
		if panel != (ui.Element{}) {
			panel.AttachTo(b, ui.AnchorBottomStart, ui.AnchorTopStart).Padding(12)
		}
	})
	return holder
}

func pickerRing(c *ui.Context, b ui.Element, chosen bool) ui.Color {
	p := theme.Of(c)
	switch {
	case chosen:
		return p.Primary
	case b.Hovered() || b.Pressed():
		return p.Foreground.Alpha(0.35)
	}
	return ui.Color{}
}

// avatarPickerChoices is the popover: Default and Shuffle over the
// pictures. Left and Right move through the choices, Up and Down by a row,
// with Default above the first; Enter or Space chooses.
func avatarPickerChoices(c *ui.Context, st *avatarPickerState, current *string, o AvatarPickerProps) {
	p := theme.Of(c)
	choose := func(avatar string) { *current, st.open = avatar, false }
	_, custom := protocol.RoleAvatarSeed(*current)
	cells := make([]ui.Element, 0, 1+len(st.choices))
	chosen := 0
	body := ui.Column(c.Key("avatars")).Gap(pickerGap).FocusGroup(ui.Horizontal)
	body.Children(func() {
		ui.Row(c.Key("head")).Gap(pickerGap).AlignItems(ui.Center).Children(func() {
			none := Ghost(c.Key("none"), o.None, false).Grow(1).Height(32).PaddingX(8).Gap(8).Justify(ui.Start).AccessSelected(!custom)
			if !custom {
				none.Background(p.Selected())
			}
			none.Children(func() {
				o.Draw(c, "", 20)
				ui.Text(c, o.None).FontSize(RowFont).SingleLine()
			}).OnClick(func() { choose("") })
			cells = append(cells, none)
			IconButton(c.Key("shuffle"), icons.Shuffle, o.Shuffle, 32, false).OnClick(func() { st.deal(*current) })
		})
		width := float32(pickerColumns*pickerCell + (pickerColumns-1)*pickerGap)
		ui.Grid(c.Key("grid")).Columns(pickerColumns).Gap(pickerGap).Width(width).Children(func() {
			for i, avatar := range st.choices {
				selected := *current == avatar
				if selected {
					chosen = i + 1
				}
				name := avatar
				if seed, ok := protocol.RoleAvatarSeed(avatar); ok && o.SeedName != nil {
					name = o.SeedName(seed)
				}
				b := ui.ButtonBase(c.Key(avatar)).Label(name).Size(pickerCell, pickerCell).
					Radius(pickerCell / 2).Cursor(ui.CursorPointer).AccessSelected(selected)
				ring := pickerRing(c, b, selected)
				b.Children(func() {
					o.Draw(c, avatar, pickerCell)
					if ring != (ui.Color{}) {
						ui.Box(c).Absolute().Top(-3).Left(-3).Size(pickerCell+6, pickerCell+6).Radius(pickerCell/2+3).Border(2, ring)
					}
				}).OnClick(func() { choose(avatar) })
				cells = append(cells, b)
			}
		})
	})
	focused := -1
	for i, cell := range cells {
		if cell.Focused() {
			focused = i
		}
	}
	target := -1
	if st.enter {
		target, st.enter = chosen, false
	}
	if body.Shortcut(0, ui.KeyDown) {
		switch {
		case focused == 0:
			target = 1
		case focused > 0 && focused+pickerColumns < len(cells):
			target = focused + pickerColumns
		}
	}
	if body.Shortcut(0, ui.KeyUp) {
		switch {
		case focused > pickerColumns:
			target = focused - pickerColumns
		case focused > 0:
			target = 0
		}
	}
	if target >= 0 {
		cells[target].Focus()
	}
}
