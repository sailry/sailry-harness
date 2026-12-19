//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// InputOTP edits a one-time code in a row of cells, one character each,
// which typing fills from the first and Backspace empties from the last,
// over a hidden text input that takes the keys, the paste and the
// accessible name. It returns that input.
func InputOTP(c *ui.Context, key any, value *string, o InputOTPProps) ui.Element {
	n, clean := o.length(), o.clean(*value)
	if string(clean) != *value {
		*value = string(clean)
	}
	root := ui.Row(c.Key(key)).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Start).Shrink(0)
	if o.Fill {
		root.AlignSelf(ui.Stretch)
	}
	last := ui.Local(root, "last", func() string { return *value })
	if *value != *last {
		*last = *value
		if len(clean) == n && o.OnComplete != nil {
			o.OnComplete(*value)
		}
	}
	var input ui.Element
	root.Children(func() {
		input = ui.TextInputBase(c.Key("input"), value).MaxLength(n).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Opacity(0).FocusRing(false)
		otpCells(c, clean, n, o, input.Focused(), false)
	})
	return input
}

// DisplayOTP uses the same cells as InputOTP without registering an editable
// field. Its caller owns the copy action and supplies an empty pending code.
func DisplayOTP(c *ui.Context, key any, code string) {
	ui.Row(c.Key(key)).FillWidth().MinWidth(0).Gap(8).Children(func() {
		otpCells(c, []rune(code), 6, InputOTPProps{Size: SizeLarge, Fill: true}, false, true)
	})
}

func otpCells(c *ui.Context, clean []rune, n int, o InputOTPProps, focused, readOnly bool) {
	p, t := theme.Of(c), c.Theme()
	w, h, font, radius := float32(32), float32(32), float32(14), p.Radius
	if o.Size == SizeLarge {
		w, h, font, radius = 48, 56, 24, p.RadiusLg
	}
	for i := range n {
		active := focused && (i == len(clean) || i == n-1 && len(clean) == n)
		border := p.Input
		if active {
			border = t.Focus
		}
		cell := ui.Row(c.Key(i))
		if o.Fill {
			cell.Grow(1).Basis(w).Shrink(1).MinWidth(0)
		} else {
			cell.Width(w)
		}
		cell.MinHeight(h).Radius(radius).Background(t.Surface).Border(1, border).
			AlignItems(ui.Center).Justify(ui.Center).FontSize(font).TextColor(p.Foreground).IgnoreInput(true).
			Children(func() {
				if i < len(clean) {
					ui.Text(c, string(clean[i])).FontFeatures("tnum")
				} else if readOnly {
					ui.Text(c, "–").TextColor(p.MutedForeground)
				}
			})
	}
}
