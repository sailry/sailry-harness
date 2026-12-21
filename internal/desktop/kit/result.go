// Result is adapted from Lobe MyGo's feedback.Result
// (github.com/lobehub/lobe-mygo pkg/feedback/result.go at 5b3ecde):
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
// Changes: sized as Kit's empty state: the icon at 24 DIP
// always in a 48 DIP round tile (EmptyMedia size_12, icon size_6), 12 between
// the parts (EmptyHeader gap_3), the title at 14 in normal weight and the
// muted color (EmptyTitle text_sm), the subtitle at 14 in the description
// color (EmptyDescription text_sm), both wrapping within 320 (max_w_80), 40
// above and below (list_content py_10), the actions 4 further down (the 16 of
// the terminal's panel gap_4); the outcome statuses Success and Warning
// dropped, as an operation's outcome is only a toast, leaving the empty
// state's Info and the load failure's Error; Card for a group without rows,
// frosted as the surface cards;
// internal/desktop/icons and the palette.

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ResultStatus picks a Result's icon and its tint.
type ResultStatus int

const (
	// ResultInfo is an empty state: the muted tile.
	ResultInfo ResultStatus = iota
	// ResultError is a view that failed to load: the danger tint.
	ResultError
)

// ResultProps is what a Result shows.
type ResultProps struct {
	// Status picks the icon and its tint.
	Status ResultStatus
	// Title and SubTitle say what is there, or what failed to load;
	// SubTitle may be "".
	Title, SubTitle string
	// Icon replaces the status's icon in its tile.
	Icon *ui.SVG
	// Extra builds the actions below, as buttons, such as Retry; nil for
	// none.
	Extra func()
	// Card frames it in a dashed card, as a group without rows.
	Card bool
}

// resultWidth is the widest a Result's text runs.
const resultWidth = 320

var resultInfo = theme.Bundle(func(p *theme.Palette) s.Attr {
	return s.Of(s.Background(p.Muted), s.TextColor(p.MutedForeground))
})
var resultError = theme.Bundle(func(p *theme.Palette) s.Attr {
	return s.Of(s.Background(p.Danger.Alpha(0.12)), s.TextColor(p.Danger))
})

// Result is an empty state or a load failure, centered: its icon in a
// round tile, a title, a subtitle and actions. It is never an operation's
// outcome, which is only a toast. It is centered across its parent and as
// high as its content: one standing for a whole empty area fills that area
// and centers down it too with s.Grow(1) and s.Justify(s.Center).
func Result(c *ui.Context, p ResultProps) ui.Element {
	glyph := p.Icon
	if glyph == nil {
		glyph = icons.Info
		if p.Status == ResultError {
			glyph = icons.Close
		}
	}
	root := ui.Column().Style(s.Padding(40, 16), s.Gap(12), s.Align(s.Center))
	if p.Card {
		root.Style(s.BorderWidth(1), s.BorderStyle(s.Dashed), s.Dynamic(func() s.Attr {
			pal := theme.Of(c)
			return s.Of(s.BorderColor(DashedBorder(pal)), s.Radius(pal.RadiusLg))
		}))
	}
	return root.Children(func() {
		colors := resultInfo
		if p.Status == ResultError {
			colors = resultError
		}
		ui.Row().Key("media").Style(s.Size(48), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0), colors(c)).Children(func() { ui.Icon(glyph).Style(s.FontSize(24)) })
		text := s.Of(s.FontSize(RowFont), s.TextAlign(s.Center), s.MaxWidth(resultWidth))
		ui.Text(p.Title).Style(text, s.Dynamic(func() s.Attr { return s.TextColor(theme.Of(c).HeadingInk()) }))
		if p.SubTitle != "" {
			ui.Text(p.SubTitle).Style(text, s.LineHeight(1.45), s.TextColor(func() s.Color { return theme.Of(c).Description() }))
		}
		if p.Extra != nil {
			ui.Row().Style(s.PaddingTop(4), s.Gap(8), s.Wrap(true), s.Justify(s.Center), s.Align(s.Center)).Children(p.Extra)
		}
	})
}

// DashedBorder returns a subtle, consistent border color for dashed
// empty-state boxes across dark and light themes.
func DashedBorder(p *theme.Palette) s.Color {
	return p.Foreground.Alpha(0.14)
}

// EmptyBox renders a compact, centered empty-state box with a rounded dashed border.
func EmptyBox(c *ui.Context, key any, text string) ui.Element {
	return ui.Column().Key(key).Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16, 14),
		s.BorderWidth(1), s.BorderStyle(s.Dashed), s.Dynamic(func() s.Attr {
			pal := theme.Of(c)
			return s.Of(s.Radius(pal.Radius), s.BorderColor(DashedBorder(pal)))
		})).Children(func() {
		ui.Text(text).Key("text").Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.TextAlign(s.Center))
	})
}
