//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// avatarTrigger leaves room for the pencil badge at the picture's corner.
func avatarTrigger(c *ui.Context, key any, label string, disabled bool, draw func(ui.Element, *ui.Signal[bool]), content func(*ui.Signal[bool])) ui.Element {
	open := ui.NewSignal(false)
	return ui.Row().Key(key).Style(s.Padding(0, 4, 4, 0)).Children(func() {
		b := ui.ButtonBase().Key("trigger").Label(label).Disabled(disabled).DimDisabled(false).HasPopup(ui.PopupDialog).Expanded(open)
		b.Style(s.Size(pickerTrigger), s.Radius(pickerTrigger/2), s.Cursor(s.CursorPointer), s.Disabled(s.Opacity(0.5))).OnClick(func() { open.Set(!open.Peek()) })
		b.Children(func() {
			draw(b, open)
			ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Right(-4), s.Bottom(-4), s.Size(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
				p := theme.Of(c)
				return s.Of(s.Background(p.Floating()), s.BorderWidth(1), s.BorderColor(p.Border), s.TextColor(p.MutedForeground))
			})).Children(func() { ui.Icon(icons.Pencil).Style(s.FontSize(10)) })
		})
		Popover(c, b, open, func(panel ui.Element) { panel.Style(s.Padding(12)); content(open) })
	})
}

// pickerRing is outside the artwork, so it never changes the cell's layout.
func pickerRing(c *ui.Context, b ui.Element, chosen func() bool, size, outset, radius float32) {
	hover, pressed := ui.NewSignal(false), ui.NewSignal(false)
	b.OnHover(hover.Set).OnPress(pressed.Set)
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(-outset), s.Left(-outset), s.Size(size+2*outset), s.Radius(radius), s.BorderWidth(2), s.BorderColor(func() s.Color {
		if chosen() {
			return theme.Of(c).Primary
		}
		if hover.Get() || pressed.Get() {
			return theme.Of(c).Foreground.Alpha(0.35)
		}
		return s.Transparent
	}))
}

// AvatarPicker opens a fresh grid on each visit. Choosing an avatar closes it.
func AvatarPicker(c *ui.Context, key any, avatar *ui.Signal[string], o AvatarPickerProps) ui.Element {
	return avatarTrigger(c, key, o.Label, o.Disabled, func(b ui.Element, open *ui.Signal[bool]) {
		ui.DynamicOn(avatar.Get, func(id string) { o.Draw(c, id, pickerTrigger) })
		pickerRing(c, b, open.Get, pickerTrigger, 0, pickerTrigger/2)
	}, func(open *ui.Signal[bool]) {
		choices := ui.NewSignalFunc(avatarChoices(avatar.Peek()), nil)
		choose := func(id string) { avatar.Set(id); open.Set(false) }
		cells := make([]ui.Element, 1+pickerColumns*pickerRows)
		body := ui.Column().Key("avatars").Style(s.Gap(pickerGap)).FocusGroup(ui.Horizontal)
		body.Children(func() {
			ui.Row().Key("head").Style(s.Gap(pickerGap), s.Align(s.Center)).Children(func() {
				defaultChosen := func() bool { _, custom := protocol.RoleAvatarSeed(avatar.Get()); return !custom }
				cells[0] = Ghost(c, o.None, false).Key("none").Style(s.Grow(1), s.Height(32), s.PaddingX(8), s.Gap(8), s.Justify(s.Start), s.Dynamic(func() s.Attr { return s.When(defaultChosen(), s.Background(theme.Of(c).Selected())) })).AccessSelected(defaultChosen).Children(func() {
					o.Draw(c, "", 20)
					ui.Text(o.None).Style(s.FontSize(RowFont), s.SingleLine(true))
				}).OnClick(func() { choose("") })
				IconButton(c, icons.Shuffle, o.Shuffle, 32, false).Key("shuffle").OnClick(func() { choices.Set(avatarChoices(avatar.Peek())) })
			})
			const width = pickerColumns*pickerCell + (pickerColumns-1)*pickerGap
			ui.Box().Key("grid").Style(s.Columns(s.Repeat(pickerColumns, s.Fr(1))), s.Gap(pickerGap), s.Width(width)).Children(func() {
				ui.Dynamic(func() {
					for i, id := range choices.Get() {
						selected := func() bool { return avatar.Get() == id }
						name := id
						if seed, ok := protocol.RoleAvatarSeed(id); ok && o.SeedName != nil {
							name = o.SeedName(seed)
						}
						b := ui.ButtonBase().Key(id).Label(name).Style(s.Size(pickerCell), s.Radius(pickerCell/2), s.Cursor(s.CursorPointer)).AccessSelected(selected)
						b.Children(func() { o.Draw(c, id, pickerCell); pickerRing(c, b, selected, pickerCell, 3, pickerCell/2+3) }).OnClick(func() { choose(id) })
						cells[i+1] = b
					}
				})
			})
		})
		// A custom choice is always dealt first. Up and Down step one row;
		// the native focus group owns Left/Right and button activation.
		if _, custom := protocol.RoleAvatarSeed(avatar.Peek()); custom {
			cells[1].AutoFocus()
		} else {
			cells[0].AutoFocus()
		}
		body.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 || (ev.Key != ui.KeyDown && ev.Key != ui.KeyUp) {
				return false
			}
			for i, cell := range cells {
				if !cell.Focused() {
					continue
				}
				switch {
				case ev.Key == ui.KeyDown && i == 0:
					cells[1].Focus()
				case ev.Key == ui.KeyDown && i+pickerColumns < len(cells):
					cells[i+pickerColumns].Focus()
				case ev.Key == ui.KeyUp && i > 0:
					cells[max(0, i-pickerColumns)].Focus()
				}
				return true
			}
			return false
		})
	})
}
