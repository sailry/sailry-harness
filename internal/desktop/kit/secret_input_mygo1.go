//go:build mygo1

package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

// SecretInput keeps the same native editor and selection as masking changes.
// Its returned input exposes OnChange, OnSubmit and focus directly.
func SecretInput(c *ui.Context, value *ui.Signal[string], shown *ui.Signal[bool], o SecretInputProps) *ui.TextInputElement {
	var input *ui.TextInputElement
	ui.Box().Style(style.Width(style.Fill)).Disabled(o.Disabled).Children(func() {
		input = ui.TextInput(value).Placeholder(o.Placeholder).Password(func() bool { return !shown.Get() })
		input.Key("input").Label(o.Label).Style(style.PaddingEnd(32), style.Width(style.Fill))
		label := func() string {
			if shown.Get() {
				return i18n.T(c, "mcp_hide_secret")
			}
			return i18n.T(c, "mcp_show_secret")
		}
		eye := GhostLook(c, ui.ButtonBase().Key("reveal"), false)
		eye.Label(label).Tooltip(label).KeepFocus().Controls(input.Element).
			Style(style.Size(24), style.Position(style.Absolute), style.Top(0), style.Bottom(0),
				style.InsetEnd(4), style.MarginY(style.AutoMargin)).
			OnClick(func() { shown.Set(!shown.Peek()) }).Children(func() {
			ui.Icon(func() *ui.SVG {
				if shown.Get() {
					return icons.EyeOff
				}
				return icons.Eye
			}).Style(style.FontSize(IconFont))
		})
	})
	return input
}
