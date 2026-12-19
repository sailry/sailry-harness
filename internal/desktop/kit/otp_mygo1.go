//go:build mygo1

// Adapted from Lobe MyGo's field.InputOTP; see otp.go for the MIT license.

package kit

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// InputOTP uses one native editor for typing, paste, submission and focus.
// Unlike OneTimeCodeInput, a full code ignores extra digits at the end.
func InputOTP(c *ui.Context, key any, value *ui.Signal[string], o InputOTPProps) *ui.TextInputElement {
	n := o.length()
	// Filter before limiting length, so separators in a paste take no slots.
	last := string(o.clean(value.Peek()))
	ui.Watch(value.Get, func(raw, _ string) {
		runes := o.clean(raw)
		code := string(runes)
		if code != raw {
			value.Set(code)
		}
		if code != last {
			last = code
			if len(runes) == n && o.OnComplete != nil {
				o.OnComplete(code)
			}
		}
	})
	chars := ui.NewMemoFunc(func() []rune { return []rune(value.Get()) }, slices.Equal[[]rune])
	var input *ui.TextInputElement
	ui.Row().Key(key).Style(style.Gap(8), style.Align(style.Center), style.AlignSelf(style.Start),
		style.Shrink(0), style.When(o.Fill, style.AlignSelf(style.Stretch))).Children(func() {
		input = ui.TextInputBase(value).Autofill(ui.AutofillOneTimeCode).Autocorrect(false)
		if !o.Alphanumeric {
			input.Keyboard(ui.KeyboardNumber)
		}
		input.Key("input").FocusRing(false).Style(style.Position(style.Absolute), style.Insets(0), style.Opacity(0))
		otpCells(c, chars.Get, n, o, input.Focused)
	})
	return input
}

// DisplayOTP shows a pending or complete pairing code without an editor.
func DisplayOTP(c *ui.Context, key any, code string) {
	chars := []rune(code)
	ui.Row().Key(key).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
		otpCells(c, func() []rune { return chars }, 6, InputOTPProps{Size: SizeLarge, Fill: true}, nil)
	})
}

func otpCells(c *ui.Context, chars func() []rune, n int, o InputOTPProps, focused func() bool) {
	w, h, font := float32(32), float32(32), float32(RowFont)
	if o.Size == SizeLarge {
		w, h, font = 48, 56, 24
	}
	for i := range n {
		cell := ui.Row().Key(i).IgnoreInput(true).Style(style.MinHeight(h), style.Align(style.Center),
			style.Justify(style.Center), style.FontSize(font), style.BorderWidth(1), style.Dynamic(func() style.Attr {
				p, t := theme.Of(c), c.Theme()
				radius, border := p.Radius, p.Input
				if o.Size == SizeLarge {
					radius = p.RadiusLg
				}
				if focused != nil && focused() && i == min(len(chars()), n-1) {
					border = t.Focus
				}
				return style.Of(style.Radius(radius), style.Background(t.Surface), style.BorderColor(border), style.TextColor(p.Foreground))
			}))
		if o.Fill {
			cell.Style(style.Grow(1), style.Basis(w), style.Shrink(1), style.MinWidth(0))
		} else {
			cell.Style(style.Width(w))
		}
		cell.Children(func() {
			if focused == nil && i >= len(chars()) {
				ui.Text("–").Style(style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				return
			}
			ui.Text(func() string {
				if code := chars(); i < len(code) {
					return string(code[i])
				}
				return ""
			}).Style(style.FontFeatures("tnum"))
		})
	}
}
