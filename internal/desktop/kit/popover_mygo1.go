//go:build mygo1

// Popover is adapted from Lobe MyGo's overlay.Popover
// (github.com/lobehub/lobe-mygo pkg/overlay/popover.go at 5b3ecde):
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
// Changes: the panel through Floating, MyGo Popover's gap, padding and
// minimum width (the anchor's), no placement or toggle of its own: the
// callers attach it and open it as before.

package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var popup = &ui.Transition{
	Animation:    ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.215, .61, .355, 1)},
	ExitDuration: 75 * time.Millisecond, ExitEase: ui.CubicBezier(.42, 0, 1, 1), Flip: true, Pose: true, Opacity: true, Size: true, Position: true,
}

// Popover mounts content beside the anchor. The callback styles and sizes
// the live panel, including on subsequent opens. Escape and outside presses
// close it; an anchor click is left to the caller's toggle.
func Popover(c *ui.Context, anchor ui.Element, open *ui.Signal[bool], content func(ui.Element), placement ...ui.Placement) {
	place := ui.Placement{Side: ui.SideBottom, Offset: 4}
	if len(placement) > 0 {
		place = placement[0]
	}
	size := anchor.Size()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		Anchored(panel, anchor, PopoverLayer)
		Floating(c, panel).Style(s.Padding(4), s.MinWidth(func() float32 { return size.Get().Width }), popupMotion(place.Side))
		layer(c, func() { content(panel) })
	}, place)
}

func popupMotion(side ui.Side) s.Attr {
	pose := toward(side, .96, 6)
	return s.Of(s.Enter(pose), s.Exit(pose), ui.Animate(popup))
}

// Snapped changes size and position immediately while keeping the exit.
func Snapped(panel ui.Element) ui.Element {
	tr := *popup
	tr.Size, tr.Position = false, false
	return panel.Style(ui.Animate(&tr))
}
