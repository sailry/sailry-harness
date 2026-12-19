//go:build mygo1

// The image viewer's chrome is adapted from Lobe MyGo's display image
// viewer chrome (github.com/lobehub/lobe-mygo pkg/display/imagechrome.go
// at 5b3ecde):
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
// Changes: the pills are Floating panels and the buttons Kit's IconButton
// with its tooltip; the reference app's toolbar with the zoom between, Copy
// and Open added; the arrows disabled at the ends as the reference app's;
// internal/desktop/icons.

package kit

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// viewerPill is a round Floating panel of the viewer's chrome.
func viewerPill(c *ui.Context, key string) ui.Element {
	return Floating(c, ui.Row().Key(key)).Style(s.Padding(4), s.Gap(2), s.Radius(999), s.Align(s.Center))
}

// chrome keeps focus on the active button as the gallery and zoom change.
func (v *Viewer[T]) chrome(c *ui.Context, act func(ImageAction)) {
	muted := s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })
	btn := func(key string, icon *ui.SVG, label string, off func() bool, do func()) {
		b := IconButton(c, icon, i18n.T(c, label), 32, false).Key(key).Style(s.Radius(999)).OnClick(do)
		if off != nil {
			b.Disabled(func() bool { v.track(); return off() })
		}
	}
	ui.Show(func() bool { v.track(); return len(v.Images) > 1 }, func() {
		ui.Row().Key("counter").Style(s.Position(s.Absolute), s.Top(16), s.Left(0), s.Right(0), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
			viewerPill(c, "count").Style(s.Padding(4, 12)).Children(func() {
				ui.Text(func() string { v.track(); return v.Counter() }).Style(s.FontSize(CaptionFont), s.FontFeatures("tnum"), muted)
			})
		})
		ui.Column().Key("prev").Style(s.Position(s.Absolute), s.Left(16), s.Top(0), s.Bottom(0), s.Justify(s.Center)).Children(func() {
			viewerPill(c, "pill").Children(func() {
				btn("prev", icons.ChevronLeft, "chat_image_previous", func() bool { return v.Index == 0 }, func() { v.Step(false) })
			})
		})
		ui.Column().Key("next").Style(s.Position(s.Absolute), s.Right(16), s.Top(0), s.Bottom(0), s.Justify(s.Center)).Children(func() {
			viewerPill(c, "pill").Children(func() {
				btn("next", icons.ChevronRight, "chat_image_next", func() bool { return v.Index == len(v.Images)-1 }, func() { v.Step(true) })
			})
		})
	})
	ui.Row().Key("toolbar").Style(s.Position(s.Absolute), s.Bottom(24), s.Left(0), s.Right(0), s.Justify(s.Center)).Children(func() {
		viewerPill(c, "bar").Style(s.Padding(4, 6)).Children(func() {
			btn("out", icons.Minus, "chat_image_zoom_out", func() bool { return v.Zoom <= MinZoom }, func() { v.ZoomBy(ZoomOut) })
			ui.Text(func() string { v.track(); return fmt.Sprintf("%d%%", int(v.Zoom*100+.5)) }).Style(s.FontSize(CaptionFont), s.FontFeatures("tnum"), s.Width(44), s.TextAlign(s.Center), muted)
			btn("in", icons.Plus, "chat_image_zoom_in", func() bool { return v.Zoom >= MaxZoom }, func() { v.ZoomBy(ZoomIn) })
			btn("fit", icons.Minimize, "chat_image_fit", nil, v.Fit)
			btn("rotate", icons.RotateCw, "chat_image_rotate", nil, v.Rotate)
			btn("flip-h", icons.FlipHorizontal, "chat_image_flip_horizontal", nil, func() { v.FlipH = !v.FlipH; v.changed() })
			btn("flip-v", icons.FlipVertical, "chat_image_flip_vertical", nil, func() { v.FlipV = !v.FlipV; v.changed() })
			// The demo's pictures are in no file: nothing copies, saves or
			// opens them.
			ui.Show(func() bool { return !Demo(c) }, func() {
				btn("copy", icons.Copy, "content_copy", nil, func() { act(ImageCopy) })
				btn("save", icons.Save, "files_download", nil, func() { act(ImageSave) })
				btn("open", icons.ExternalLink, "files_open_system", nil, func() { act(ImageOpen) })
			})
		})
	})
}
