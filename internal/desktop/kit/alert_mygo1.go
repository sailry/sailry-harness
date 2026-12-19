//go:build mygo1

// Alert is adapted from Lobe MyGo's feedback.Alert
// (github.com/lobehub/lobe-mygo pkg/feedback/alert.go at 5b3ecde):
//
// MIT License
//
// Copyright (c) 2026 LobeHub
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: the soft variant only, Sailry's palette and Tone, no close
// button, and an action slot after the text.

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Alert is a soft inline status with an optional trailing action.
func Alert(c *ui.Context, key any, tone Tone, text string, action func()) ui.Element {
	icon := icons.Info
	switch tone {
	case Positive:
		icon = icons.CircleCheck
	case Caution:
		icon = icons.TriangleAlert
	case Negative:
		icon = icons.CircleX
	}
	return ui.Row().Key(key).Role(ui.RoleStatus).Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(10, 12), s.FontSize(RowFont), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		accent := tone.color(p)
		return s.Of(s.Radius(p.Radius), s.TextColor(p.Foreground), s.Background(p.Background.Mix(accent, .05)), s.Shadow(s.BoxShadow{Inset: true, Spread: 1, Color: accent.Alpha(.14)}))
	})).Children(func() {
		ui.Icon(icon).Style(s.FontSize(16), s.TextColor(func() s.Color { return tone.color(theme.Of(c)) }), s.Shrink(0))
		ui.Text(text).Style(s.LineHeight(20.0/RowFont), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if action != nil {
			action()
		}
	})
}
