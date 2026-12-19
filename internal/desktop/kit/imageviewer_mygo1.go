//go:build mygo1

// The image viewer is adapted from Lobe MyGo's display image viewer
// (github.com/lobehub/lobe-mygo pkg/display/imageviewer.go at 5b3ecde),
// with the ease it uses (pkg/motion/easing.go EaseOut):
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
// Changes: the state is the app's Viewer, which the caller keeps, with the
// reference app's zoom limits and step, wheel rate, fit and pan bounds, its
// keys and its flips; the viewer is MyGo's DialogBase, which closes on
// Escape; the open flight from the thumbnail and the double click zoom left
// out; the backdrop the palette's; the ease inlined.

package kit

import (
	"math"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Zoom limits and steps of the image viewer.
const (
	MinZoom   = 0.25
	MaxZoom   = 8
	ZoomIn    = 1.25
	ZoomOut   = 0.8
	wheelRate = 0.008
)

// Viewer is the image viewer's state: the gallery it opened on, the picture
// shown, and how it is zoomed, panned, turned and flipped. Its methods are
// usable before mounting; ImageViewer binds them to the native dialog.
type Viewer[T any] struct {
	Open   bool
	Images []T
	Index  int
	Zoom   float32
	Turns  int // quarter turns clockwise
	FlipH  bool
	FlipV  bool
	X, Y   float32 // pan in DIPs
	// The gallery can be used before it is mounted. Once mounted, only a
	// change of slide replaces the picture; pose changes retain playback.
	open        *ui.Signal[bool]
	slide, pose *ui.Signal[uint64]
}

func (v *Viewer[T]) track() { v.pose.Get() }

func (v *Viewer[T]) changed() {
	if v.pose != nil {
		v.pose.Set(v.pose.Peek() + 1)
	}
}

func (v *Viewer[T]) switchImage() {
	if v.slide != nil {
		v.slide.Set(v.slide.Peek() + 1)
	}
}

// IsOpen follows the native dialog, including Escape and outside clicks.
func (v *Viewer[T]) IsOpen() bool {
	if v.open == nil {
		return v.Open
	}
	return v.open.Get()
}

// Close dismisses the gallery and releases its references to the images.
func (v *Viewer[T]) Close() {
	v.Open = false
	v.Images = nil
	if v.open != nil {
		v.open.Set(false)
	}
}

// Show opens the viewer on list at i, fitted.
func (v *Viewer[T]) Show(list []T, i int) {
	if len(list) == 0 {
		v.Close()
		return
	}
	v.Open, v.Images, v.Index = true, list, min(max(i, 0), len(list)-1)
	v.Fit()
	if v.open != nil {
		if v.open.Peek() {
			v.switchImage()
		} else {
			v.open.Set(true)
		}
	}
}

// ZoomBy zooms by factor within MinZoom and MaxZoom; back at the fitted size
// or under, the picture is centered again.
func (v *Viewer[T]) ZoomBy(factor float32) {
	if factor <= 0 || math.IsInf(float64(factor), 0) || math.IsNaN(float64(factor)) {
		return
	}
	v.Zoom = min(MaxZoom, max(MinZoom, v.Zoom*factor))
	if v.Zoom <= 1 {
		v.X, v.Y = 0, 0
	}
	v.changed()
}

// Fit shows the picture whole again, unturned, unpanned.
func (v *Viewer[T]) Fit() {
	v.Zoom, v.Turns, v.FlipH, v.FlipV, v.X, v.Y = 1, 0, false, false, 0, 0
	v.changed()
}

// Rotate turns the picture a quarter clockwise.
func (v *Viewer[T]) Rotate() {
	v.Turns = (v.Turns + 1) % 4
	v.changed()
}

// Step shows the next or previous picture, staying at the ends, fitted.
func (v *Viewer[T]) Step(next bool) {
	i := v.Index - 1
	if next {
		i = v.Index + 1
	}
	if i < 0 || i >= len(v.Images) {
		return
	}
	v.Index = i
	v.Fit()
	v.switchImage()
}

// Counter is where the gallery is, "2 / 5"; "" for one picture.
func (v *Viewer[T]) Counter() string {
	if len(v.Images) < 2 {
		return ""
	}
	return strconv.Itoa(v.Index+1) + " / " + strconv.Itoa(len(v.Images))
}

// Pan moves the picture by dx, dy, kept so that a picture rendered at w, h
// larger than the canvas cw, ch never leaves an edge inside it.
func (v *Viewer[T]) Pan(dx, dy, w, h, cw, ch float32) {
	hx, hy := max((w-cw)/2, 0), max((h-ch)/2, 0)
	v.X = min(hx, max(-hx, v.X+dx))
	v.Y = min(hy, max(-hy, v.Y+dy))
	v.changed()
}

// Key applies the viewer's key, without modifiers but Shift for +: ← → step,
// + = − zoom, 0 fits. It reports whether the key was one.
func (v *Viewer[T]) Key(mods ui.Modifiers, key ui.Key) bool {
	switch {
	case mods == 0 && key == ui.KeyLeft:
		v.Step(false)
	case mods == 0 && key == ui.KeyRight:
		v.Step(true)
	case (mods == 0 || mods == ui.Shift) && key == ui.KeyEqual:
		v.ZoomBy(ZoomIn)
	case mods == 0 && key == ui.KeyMinus:
		v.ZoomBy(ZoomOut)
	case mods == 0 && key == ui.Key0:
		v.Fit()
	default:
		return false
	}
	return true
}

// FitImage is the size a w by h picture shows at, zoom 1, on a canvas cw by
// ch: at most its own size, 960 by 640 and 82% of the canvas.
func FitImage(w, h, cw, ch float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	k := min(1, 960/w, 640/h, cw*0.82/w, ch*0.82/h)
	return w * k, h * k
}

// ImageAction is what the viewer's toolbar asks of the picture shown.
type ImageAction int

const (
	ImageCopy ImageAction = iota
	ImageSave
	ImageOpen
)

// ViewerItem is a picture as the viewer shows it.
type ViewerItem struct {
	Source    ui.ImageSource // nil while it loads
	Animation *ui.VideoPlayer
	Name      string
}

var (
	viewerSwitch = ui.Animation{Spring: ui.SpringOptions{Stiffness: 304.6, Damping: 34.9, Mass: 1}}
	viewerFade   = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(0.215, 0.61, 0.355, 1)}
)

const switchFromScale = 0.96

// ImageViewer draws v over the window while it is open: the picture item
// gives fitted to the window, zoomed by the wheel, a pinch, the keys and
// the toolbar, panned by dragging, turned and flipped; the counter and
// the previous and next arrows for a gallery; a click beside the picture,
// not on it, closing it; and the toolbar
// (zoom out, the zoom, zoom in, fit, rotate, flip, copy, save, open),
// whose Copy, Save and Open call act with the picture. Escape closes it.
func ImageViewer[T any](c *ui.Context, v *Viewer[T], item func(T) ViewerItem, act func(ImageAction, T)) {
	if !v.Open || len(v.Images) == 0 {
		v.Open = false
		v.Images = nil
	} else {
		v.Index = min(max(v.Index, 0), len(v.Images)-1)
	}
	open := ui.NewSignal(v.Open)
	v.open, v.slide, v.pose = open, ui.NewSignal(uint64(0)), ui.NewSignal(uint64(0))
	ui.OnCleanup(func() {
		if v.open == open {
			v.open, v.slide, v.pose = nil, nil, nil
			v.Open = false
			v.Images = nil
		}
	})
	ui.Watch(open.Get, func(show, _ bool) {
		v.Open = show
		if !show {
			v.Images = nil
		}
	})
	window := c.Size()
	ui.DialogBase(open, func(back, panel ui.Element) {
		NoteModal(c)
		fade := ui.NewAnimated(0, viewerFade)
		fade.Set(1)
		back.Style(s.Background(func() s.Color { return theme.Of(c).Backdrop().Alpha(.85 * fade.Get()) }))
		panel.Style(s.Size(s.Fill)).Label(func() string { return i18n.T(c, "chat_image_preview") })
		for _, k := range []struct {
			mods ui.Modifiers
			key  ui.Key
		}{{0, ui.KeyLeft}, {0, ui.KeyRight}, {0, ui.KeyEqual}, {ui.Shift, ui.KeyEqual}, {0, ui.KeyMinus}, {0, ui.Key0}} {
			panel.OverlayShortcut(k.mods, k.key, func() { v.Key(k.mods, k.key) })
		}
		stage := ui.Box().Key("stage").Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), s.Cursor(s.CursorGrab))
		stage.OnScroll(func(ev ui.ScrollEvent) bool {
			v.ZoomBy(float32(math.Exp(float64(-ev.DY * wheelRate))))
			return true
		})
		stage.OnPinch(func(ev ui.Pinch) { v.ZoomBy(ev.Scale) })
		var picture ui.Element
		var last ui.Point
		stage.OnPointer(func(ev ui.PointerEvent) {
			if ev.Button != 0 {
				return
			}
			if ev.Kind == ui.PointerMove {
				shown, canvas := picture.Bounds(), stage.Bounds()
				v.Pan(ev.Window.X-last.X, ev.Window.Y-last.Y, shown.W, shown.H, canvas.W, canvas.H)
			}
			last = ev.Window
		})
		stage.Children(func() {
			// Read the transformed bounds at hit time, including the switch spring.
			ui.Box().Key("dismiss").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Bottom(0), s.Right(0)).HitTest(func(x, y float32, _ ui.Rect) bool {
				shown := picture.Bounds()
				return x < shown.X || x > shown.X+shown.W || y < shown.Y || y > shown.Y+shown.H
			}).OnClick(v.Close)
			ui.DynamicOn(v.slide.Get, func(_ uint64) {
				arrival := ui.NewAnimated(0, viewerSwitch)
				arrival.Set(1)
				selected := v.Images[v.Index]
				ui.DynamicOn(func() ViewerItem { return item(selected) }, func(it ViewerItem) {
					if it.Source == nil {
						picture = ui.Element{}
						Image(c, nil, ImageProps{Width: 320, Height: 220, MediaLoading: true, Alt: i18n.T(c, "chat_image_loading")})
						return
					}
					picture = imageFrame(it.Source, it.Animation).Fit(ui.Contain).Key(v.Index).Label(it.Name)
					picture.Style(s.Dynamic(func() s.Attr {
						v.track()
						size := window.Get()
						iw, ih := ui.ImageSize(it.Source)
						if it.Animation != nil {
							pw, ph := it.Animation.Size()
							iw, ih = float32(pw), float32(ph)
						}
						if v.Turns%2 == 1 {
							iw, ih = ih, iw
						}
						bw, bh := FitImage(iw, ih, size.Width, size.Height)
						if v.Turns%2 == 1 {
							bw, bh = bh, bw
						}
						a := arrival.Get()
						scale := v.Zoom * (switchFromScale + (1-switchFromScale)*a)
						sx, sy := scale, scale
						if v.FlipH {
							sx = -sx
						}
						if v.FlipV {
							sy = -sy
						}
						return s.Of(s.Width(bw), s.Height(bh), s.Translate(v.X, v.Y), s.ScaleX(sx), s.ScaleY(sy), s.Rotate(float32(90*(v.Turns%4))), s.Opacity(min(1, a*2)))
					}))
				})
			})
		})
		v.chrome(c, func(a ImageAction) { act(a, v.Images[v.Index]) })
	})
}
