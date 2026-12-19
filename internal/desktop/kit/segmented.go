// Segmented is adapted from Lobe MyGo's action.Segmented
// (github.com/lobehub/lobe-mygo pkg/action/segmented.go at 5b3ecde):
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
// Changes: Sailry's palette (the track on the muted surface, without the
// source's faint border, which has no slot here; the active segment
// inverted, the foreground under the background's color), the filled
// variant only, sizes whose default matches a text input's height, and
// the ease inlined.

package kit

import "github.com/egoist/mygo/ui"

// Size is a control's size.
type Size int

const (
	SizeDefault Size = iota
	SizeSmall
	SizeLarge
)

// SegmentedProps are a Segmented's options.
type SegmentedProps struct {
	// Size sets the segments' padding and font: the default is as high as
	// a text input or a Select.
	Size Size
	// Block stretches the track across its parent and shares the width
	// between the segments.
	Block bool
	// Natural keeps each Block segment at least as wide as its label, so
	// that a track too narrow for equal shares does not shorten one.
	Natural bool
	// Icons, when set, puts Icons[i] (nil for none) before option i's label.
	Icons []*ui.SVG
	// Disabled keeps the choice from changing.
	Disabled bool
}

// EaseOut is Lobe MyGo's motion.EaseOut.
var EaseOut = ui.CubicBezier(0.215, 0.61, 0.355, 1)

// segmentMetrics are a segment's padding and font for its size. The track
// pads 3 around segments padded py: with the 14 DIP font, the default is a
// text input's height (MyGo's: 6 DIP padding and a 1 DIP border around the
// line).
func segmentMetrics(size Size) (py, px, font float32) {
	switch size {
	case SizeSmall:
		return 2, 10, 12
	case SizeLarge:
		return 6, 16, 14
	}
	return 4, 12, 14
}

// SegmentedWidth is how wide a Segmented of options is with every label
// whole, for a container sized to fit it.
func SegmentedWidth(c *ui.Context, options []string, o SegmentedProps) float32 {
	width := float32(2*3 + 4*max(len(options)-1, 0))
	for i, option := range options {
		width += segmentWidth(c, option, i < len(o.Icons) && o.Icons[i] != nil, o.Size)
	}
	return width
}
