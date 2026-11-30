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

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Field draws a label above its control and an optional hint below it.
func Field(c *ui.Context, key any, label, hint string, control func()) {
	p := theme.Of(c)
	size := c.Theme().FontSize
	ui.Column(c.Key(key)).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(size).FontWeight(500).TextColor(p.PopoverForeground)
		control()
		if hint != "" {
			ui.Text(c, hint).FontSize(size).TextColor(p.MutedForeground)
		}
	})
}

// Dialog is Lobe MyGo's Modal placed as Kit places its dialogs: a tenth of
// the window down rather than centered, on DialogBase, the backdrop dimming
// in and the panel (Floating) scaling and fading in, and out again as it
// closes while the caller still builds it, with a close button at its top
// right; Escape and a click on the backdrop close it. fn builds the content.
// It returns the panel, or nil while closed.
//
// Changes: our placement, padding and gap, the panel through Floating,
// the backdrop in the palette's Backdrop, no title or footer of its own
// (the callers build theirs), the eases inlined.
func Dialog(c *ui.Context, open *bool, fn func(), options ...DialogOptions) ui.Element {
	o := DialogOptions{}
	if len(options) > 0 {
		o = options[0]
	}
	return dialog(c, open, true, o, fn)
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

// DialogBody is a Dialog's scrolling body. A scroll clips at its edge, so
// it reaches dialogRingRoom into the Dialog's padding and pads its content
// back by as much: the content sits where it did, and the focus ring of a
// control at an edge draws whole instead of cut by the clip.
func DialogBody(c *ui.Context) ui.Element {
	return ui.Scroll(c).Margin(-dialogRingRoom).Padding(dialogRingRoom)
}

// DialogHeader renders a standard modal header with title and optional
// non-empty subtitle lines, keeping clear of Dialog's top-right close button
// and applying consistent bottom spacing before the modal body.
func DialogHeader(c *ui.Context, title string, subtitle ...string) ui.Element {
	p := theme.Of(c)
	size := c.Theme().FontSize
	return ui.Column(c.Key("head")).FillWidth().Shrink(0).Gap(4).Padding(0, dialogHeaderInset, dialogHeaderBottom, 0).Children(func() {
		ui.Text(c, title).FontSize(size).FontWeight(600).TextColor(p.PopoverForeground)
		for _, line := range subtitle {
			if line != "" {
				ui.Text(c, line).FontSize(size).TextColor(p.MutedForeground)
			}
		}
	})
}

// DialogHeaderRow renders a horizontal modal header (for a back button, icon,
// or trailing badge) with the same close-button clearance and bottom spacing as
// DialogHeader.
func DialogHeaderRow(c *ui.Context, fn func()) ui.Element {
	return ui.Row(c.Key("head")).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Padding(0, dialogHeaderInset, dialogHeaderBottom, 0).Children(func() {
		if fn != nil {
			fn()
		}
	})
}

// DialogFooter renders a standard modal action row with consistent top spacing
// below the modal body. Callers needing left/right alignment can chain
// .Justify(ui.SpaceBetween) or include ui.Spacer inside fn.
func DialogFooter(c *ui.Context, fn func()) ui.Element {
	return ui.Row(c.Key("footer")).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Justify(ui.End).Padding(dialogFooterTop, 0, 0, 0).Children(func() {
		if fn != nil {
			fn()
		}
	})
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
	// Close, when set, runs on the close button in place of clearing *open,
	// so a dialog with nested views can close entirely while Escape and the
	// backdrop still clear *open, for it to step back.
	Close func()
}

// BareDialog is Dialog without its close button, for content that draws
// its own (the welcome guide's banner).
func BareDialog(c *ui.Context, open *bool, fn func()) ui.Element {
	return dialog(c, open, false, DialogOptions{}, fn)
}

func dialog(c *ui.Context, open *bool, closer bool, o DialogOptions, fn func()) ui.Element {
	p := theme.Of(c)
	w, h := c.Size()
	st := ui.Local(ui.Box(c).Absolute().Size(0, 0), "dialog", func() dialogState { return dialogState{} })
	if *open {
		st.shown, st.closing = true, false
	} else if st.shown {
		st.closing = true
	}
	if !st.shown {
		return ui.Element{}
	}
	gone := false
	var out ui.Element
	NoteModal(c)
	// Earlier overlays can appear as the pointer moves. Keep the dialog's
	// controls attached to its own state so a press survives that change.
	ui.DialogBase(c.Key(st), &st.shown, func(back, panel ui.Element) {
		out = panel
		if !st.entered {
			st.entered = true
			panel.Jump("shown", 0)
			back.Jump("dim", 0)
		}
		target, anim := float32(1), dialogIn
		if st.closing {
			target, anim = 0, dialogOut
			back.IgnoreInput(true)
		}
		shown := panel.AnimateTo("shown", target, anim)
		dim := back.AnimateTo("dim", target, dialogFade)
		gone = st.closing && shown <= 0 && dim <= 0
		from := float32(0.97)
		if st.closing {
			from = 0.98
		}
		scale := from + (1-from)*shown
		// Light mode dims less: a dark veil over a light page reads heavy.
		veil := float32(0.4)
		if !p.Dark {
			veil = 0.25
		}
		back.Background(p.Backdrop().Alpha(veil * dim))
		if o.Bleed {
			back.Justify(ui.Center)
			panel.Padding(0).Gap(0).MaxWidth(w - 48).MaxHeight(h - 48).Clip()
		} else {
			back.Justify(ui.Start).Padding(h/10, 0, 0, 0)
			panel.Padding(dialogPadding).Gap(dialogGap).MaxWidth(w - 40).MaxHeight(h*0.9 - 20)
		}
		FloatingDialog(c, panel).Scale(scale, scale).Opacity(shown)
		fn()
		if !closer {
			return
		}
		b := ui.ButtonBase(c.Key("dialog-close")).Label(i18n.T(c, "close")).Size(28, 28).Radius(p.Radius).Absolute().Top(12).Right(12).
			Center().Cursor(ui.CursorPointer).Transition(dialogHover)
		if b.Hovered() {
			b.Background(p.Hover).TextColor(p.Foreground)
		} else {
			b.TextColor(p.MutedForeground)
		}
		b.Children(func() { ui.Icon(c, icons.Close).FontSize(16) })
		if b.Clicked() {
			if o.Close != nil {
				o.Close()
			} else {
				*open = false
			}
		}
	})
	switch {
	case !st.shown:
		*open, st.shown, st.closing = false, true, true
		c.Invalidate()
	case gone:
		*st = dialogState{}
		c.Invalidate()
	}
	return out
}

// dialogState keeps a dialog built while it leaves (Lobe MyGo's present):
// DialogBase stops building it the frame it closes, so its exit would not
// play.
type dialogState struct{ shown, closing, entered bool }

var (
	dialogEase  = ui.CubicBezier(0.32, 0.72, 0, 1)
	dialogHover = ui.ElementTransition{Duration: 160 * time.Millisecond, Ease: dialogEase, Colors: true}
	dialogIn    = ui.Animation{Duration: 220 * time.Millisecond, Ease: dialogEase}
	dialogOut   = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.CubicBezier(0.4, 0, 1, 1)}
	dialogFade  = ui.Animation{Duration: 180 * time.Millisecond, Ease: dialogEase}
)
