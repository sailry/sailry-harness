//go:build mygo1

// Dialog's body is adapted from Lobe MyGo's feedback.Modal and present
// (github.com/lobehub/lobe-mygo pkg/feedback/modal.go and dialog.go at
// 5b3ecde):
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

package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Field draws a label above its control and an optional hint below it.
func Field(c *ui.Context, key any, label, hint string, control func()) {
	ui.Column().Key(key).Style(s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).PopoverForeground }))
		control()
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(RowFont), s.LineHeight(1.4), s.TextColor(func() s.Color { return theme.Of(c).Description() }))
		}
	})
}

// dialogPadding is a Dialog's padding around its content, and dialogGap is the
// vertical gap between its direct children (header, body, footer).
const (
	dialogPadding = 20
	dialogGap     = 12
	// dialogHeaderInset clears the top-right 28 DIP close button with breathing room.
	dialogHeaderInset = 32
	// dialogHeaderBottom adds to dialogGap (12) for 20 DIP effective header-to-body spacing.
	dialogHeaderBottom = 8
	// dialogFooterTop adds to dialogGap (12) for 24 DIP effective body-to-footer spacing.
	dialogFooterTop = 12
)

// DialogInset is how far a Dialog's content sits from each side of the
// panel: its padding and the panel's 1 DIP edge. A dialog sized to fit
// content of a known width adds it on both sides.
const DialogInset = dialogPadding + 1

// dialogRingRoom is how far a focus ring reaches past its control: MyGo's
// ring margin for the theme's default ring.
const dialogRingRoom = 4

// DialogBody extends the clip into the padding to leave room for focus rings.
func DialogBody(c *ui.Context) ui.Element {
	return ui.ScrollView().Style(s.Margin(-dialogRingRoom), s.Padding(dialogRingRoom))
}

// DialogHeader reserves the close button's corner and the title-to-body gap.
func DialogHeader(c *ui.Context, title string) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Padding(0, dialogHeaderInset, dialogHeaderBottom, 0)).Children(func() {
		ui.Text(title).Style(s.FontSize(DialogTitleFont), s.TextColor(func() s.Color { return theme.Of(c).PopoverForeground }))
	})
}

// DialogHeaderRow uses the same inset for a custom header.
func DialogHeaderRow(c *ui.Context, fn func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(8), s.Align(s.Center), s.Padding(0, dialogHeaderInset, dialogHeaderBottom, 0))
	if fn != nil {
		row.Children(fn)
	}
	return row
}

// DialogFooter aligns actions at the end and leaves 24 DIP above them.
func DialogFooter(c *ui.Context, fn func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(8), s.Align(s.Center), s.Justify(s.End), s.Padding(dialogFooterTop, 0, 0, 0))
	if fn != nil {
		row.Children(fn)
	}
	return row
}

// DialogOptions change how Dialog frames its content.
type DialogOptions struct {
	// Bleed is a dialog whose content draws to the panel's edges, as a file
	// manager's window: no padding or gap, the content clipped to the
	// panel's radius, and the panel centered in the window, 24 DIP clear of
	// its edges, rather than a tenth down. The content gives the panel its
	// size and keeps clear of the close button, 28 DIP square, 12 from the
	// top and the right.
	Bleed bool
	// Close, when set, runs on the close button in place of clearing open,
	// so a dialog with nested views can close entirely while Escape and the
	// backdrop still clear open, for it to step back.
	Close func()
}

// Dialog mounts a modal each time open becomes true. Size and label the
// panel in fn; MyGo owns focus, outside presses, Escape and exit retention.
func Dialog(c *ui.Context, open *ui.Signal[bool], fn func(ui.Element), options ...DialogOptions) {
	var o DialogOptions
	if len(options) > 0 {
		o = options[0]
	}
	dialog(c, open, true, o, fn)
}

// BareDialog leaves the close control to the content.
func BareDialog(c *ui.Context, open *ui.Signal[bool], fn func(ui.Element)) {
	dialog(c, open, false, DialogOptions{}, fn)
}

var (
	dialogEase   = ui.CubicBezier(.32, .72, 0, 1)
	dialogIn     = ui.Animation{Duration: 220 * time.Millisecond, Ease: dialogEase}
	dialogMotion = &ui.Transition{Animation: dialogIn, ExitDuration: 120 * time.Millisecond, ExitEase: ui.CubicBezier(.4, 0, 1, 1), Pose: true, Opacity: true}
	dialogHover  = &ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: dialogEase}, Colors: true}
	dialogFade   = &ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: dialogEase}, Opacity: true}
)

func dialog(c *ui.Context, open *ui.Signal[bool], closer bool, o DialogOptions, fn func(ui.Element)) {
	size := c.Size()
	ui.DialogBase(open, func(back, panel ui.Element) {
		NoteModal(c)
		back.Style(s.Background(func() s.Color {
			p := theme.Of(c)
			if p.Dark {
				return p.Backdrop().Alpha(.4)
			}
			return p.Backdrop().Alpha(.25)
		}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(dialogFade))
		if !o.Bleed {
			back.Style(s.Justify(s.Start), s.PaddingTop(func() float32 { return size.Get().Height / 10 }))
		}
		FloatingDialog(c, panel).Style(s.Dynamic(func() s.Attr {
			room := size.Get()
			rim := float32(0)
			if theme.Of(c).Variant == nil {
				rim = 1
			}
			if o.Bleed {
				return s.Of(s.Padding(rim), s.Gap(0), s.MaxWidth(max(0, room.Width-48)), s.MaxHeight(max(0, room.Height-48)), s.Overflow(s.Clip))
			}
			return s.Of(s.Padding(dialogPadding+rim), s.Gap(dialogGap), s.MaxWidth(max(0, room.Width-40)), s.MaxHeight(max(0, room.Height*.9-20)))
		}), s.Enter(s.Scale(.97), s.Opacity(0)), s.Exit(s.Scale(.98), s.Opacity(0)), ui.Animate(dialogMotion))
		fn(panel)
		if !closer {
			return
		}
		ui.ButtonBase().Label(func() string { return i18n.T(c, "close") }).Style(
			s.Size(28, 28), s.Position(s.Absolute), s.Top(12), s.Right(12), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				p := theme.Of(c)
				return s.Of(s.Radius(p.Radius), s.TextColor(p.MutedForeground), s.Hover(s.Background(p.Hover), s.TextColor(p.Foreground)))
			}), ui.Animate(dialogHover),
		).Children(func() { ui.Icon(icons.Close).Style(s.FontSize(16)) }).OnClick(func() {
			if o.Close != nil {
				o.Close()
			} else {
				open.Set(false)
			}
		})
	})
}
