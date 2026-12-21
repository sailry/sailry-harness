// Image and ImageGroup are adapted from Lobe MyGo's display.Image and
// display.ImageGroup (github.com/lobehub/lobe-mygo pkg/display/image.go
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
// Changes: a click calls OnOpen, and ImageGroup opens the caller's Viewer,
// which the caller draws with ImageViewer once; Fill for a box the caller
// sizes; Radius; the frame and the failed placeholder in the palette's muted
// and border colors; a nil source loads as Kit's Skeleton, still and muted
// with QuietLoading;
// internal/desktop/icons; Lobe's download hook is the viewer's Save.

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ImageVariant is an Image's frame.
type ImageVariant int

const (
	ImageFilled     ImageVariant = iota // the muted fill behind the picture, bordered
	ImageOutlined                       // bordered on the background
	ImageBorderless                     // neither
)

// ImageProps are an Image's.
type ImageProps struct {
	// Width and Height size the box; Size sets both. With none set the
	// picture shows at its own size, at most its parent's width, unless
	// Fill.
	Width, Height, Size float32
	// Fill has the picture fill a box the caller sizes on the element
	// returned.
	Fill bool
	// Contain fits the whole picture inside the box instead of covering it.
	Contain bool
	// Variant picks the frame; Radius rounds it, the palette's large
	// radius when zero.
	Variant ImageVariant
	Radius  float32
	// Loading shows a Skeleton in the box, as a nil source does.
	Loading bool
	// QuietLoading uses a stationary, muted placeholder for transient previews.
	QuietLoading bool
	// MediaLoading draws the reply's mosaic until pixels arrive.
	MediaLoading bool
	// SourceInView resolves pixels for a sized tile only when it is in view.
	SourceInView func() (ui.ImageSource, *ui.VideoPlayer)
	// OpenWhileLoading keeps a known image actionable if its pixels are gone.
	OpenWhileLoading bool
	// Failed shows the placeholder picture, as when it could not load.
	Failed bool
	// Alt names the picture for assistive technology.
	Alt string
	// OnOpen, set, makes the picture a button that calls it, as to open
	// the viewer.
	OnOpen func()
	// Actions builds buttons at the top right, shown while the pointer is
	// on the picture unless AlwaysShowActions.
	Actions           func()
	AlwaysShowActions bool
}

// Image shows src in a rounded frame: a Skeleton while src is nil or
// Loading, the placeholder once Failed. With OnOpen, a click calls it.
func Image(c *ui.Context, src ui.ImageSource, p ImageProps) ui.Element {
	pal := ui.Untrack(func() *theme.Palette { return theme.Of(c) })
	w, h := p.Width, p.Height
	if w == 0 {
		w = p.Size
	}
	if h == 0 {
		h = p.Size
	}
	radius := p.Radius
	if radius == 0 {
		radius = pal.RadiusLg
	}
	placeholder := SkeletonProps{Radius: radius, Secondary: p.QuietLoading}
	if p.QuietLoading {
		placeholder.Animation = SkeletonStatic
	}
	if !p.MediaLoading && p.SourceInView == nil && (p.Loading || src == nil) && !p.Failed {
		placeholder.Width, placeholder.Height = w, h
		block := Skeleton(c, placeholder)
		if p.Fill {
			block.Style(s.Size(s.Fill))
		}
		if p.Alt != "" {
			block.Label(p.Alt)
		}
		return block
	}
	open := p.OnOpen != nil && !p.Failed && (p.OpenWhileLoading || !p.Loading && (src != nil || p.SourceInView != nil))
	var root ui.Element
	if open {
		root = ui.ButtonBase().Style(s.Direction(s.Vertical), s.Cursor(s.CursorPointer)).OnClick(p.OnOpen)
	} else {
		root = ui.Box()
	}
	root.Style(s.Radius(radius), s.Overflow(s.Clip), s.Shrink(0)).Unselectable()
	if p.Alt != "" {
		root.Label(p.Alt)
	}
	sized := w > 0 || h > 0 || p.Fill
	if w > 0 {
		root.Style(s.Width(w))
	}
	if h > 0 {
		root.Style(s.Height(h))
	}
	if !sized {
		root.Style(s.MaxWidth(s.Fill))
	}
	// Reading the source in a memo owns the subscription only while the
	// tile is visible. Offscreen rows drop the mounted image and player.
	inView := func() bool { return true }
	if p.SourceInView != nil && !p.Failed {
		inView = root.InView(ui.InViewOptions{}).Get
	}
	type frame struct {
		source ui.ImageSource
		player *ui.VideoPlayer
	}
	pixels := ui.NewMemo(func() frame {
		f := frame{source: src}
		if p.SourceInView != nil && !p.Failed && inView() {
			f.source, f.player = p.SourceInView()
		}
		return f
	})
	loading := func() bool { return (p.Loading || pixels.Get().source == nil) && !p.Failed }
	if open && p.SourceInView != nil && !p.OpenWhileLoading {
		// Keep the visibility reader mounted as pixels arrive or leave the viewport.
		root.Disabled(loading).DimDisabled(false).Style(s.Disabled(s.Cursor(s.CursorDefault)))
	}
	if p.Variant != ImageBorderless {
		root.Style(s.Dynamic(func() s.Attr {
			if loading() && !p.OpenWhileLoading {
				return s.Of()
			}
			palette := theme.Of(c)
			background := palette.Muted
			if p.Variant == ImageOutlined {
				background = palette.Background
			}
			return s.Of(s.BorderWidth(1), s.BorderColor(palette.Border), s.Background(background))
		}))
	}
	if p.MediaLoading && !p.Failed {
		mediaCover(c, root, radius, loading, inView)
		if !open {
			root.Role(ui.RoleImage)
		}
	}
	root.Children(func() {
		ui.DynamicOn(pixels.Get, func(f frame) {
			switch {
			case p.Failed:
				imageFallback(c, w, h, sized)
			case p.Loading || f.source == nil:
				if !p.MediaLoading {
					Skeleton(c, placeholder).Style(s.Size(s.Fill))
				}
			default:
				img := imageFrame(f.source, f.player).Fit(ui.Cover)
				if p.Contain {
					img.Fit(ui.Contain)
				}
				if sized {
					img.Style(s.Size(s.Fill))
				} else {
					img.Style(s.MaxWidth(s.Fill))
				}
			}
		})
		if p.Actions != nil {
			hover := ui.NewSignal(false)
			root.OnHover(hover.Set)
			ui.Show(func() bool {
				return (!p.MediaLoading || !loading()) && (p.AlwaysShowActions || hover.Get() || root.FocusWithin())
			}, func() {
				ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.ZIndex(1)).Children(p.Actions)
			})
		}
	})
	return root
}

func imageFrame(src ui.ImageSource, player *ui.VideoPlayer) *ui.ImageElement {
	if player != nil {
		return ui.Video(player)
	}
	return ui.Image(func() ui.ImageSource { return src })
}

// imageFallback is the placeholder of a picture that could not load.
func imageFallback(c *ui.Context, w, h float32, sized bool) {
	box := ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		return s.Of(s.Background(p.Muted), s.TextColor(p.MutedForeground))
	}))
	if sized {
		box.Style(s.Size(s.Fill))
	} else {
		box.Style(s.Size(128))
	}
	side := min(w, h)
	if side <= 0 {
		side = max(w, h, 128)
	}
	box.Children(func() { ui.Icon(icons.Image).Style(s.FontSize(max(16, side*.28))) })
}

// ImageGroup builds list's pictures in root, each the Image image gives
// that, clicked, opens v on the whole list at its own index, so the
// viewer steps through them with its counter. The caller draws v with
// ImageViewer once. It returns root.
func ImageGroup[T any](c *ui.Context, root ui.Element, v *Viewer[T], list []T, image func(i int, it T) (ui.ImageSource, ImageProps)) ui.Element {
	return root.Children(func() {
		for i, it := range list {
			src, p := image(i, it)
			p.OnOpen = func() { v.Show(list, i) }
			Image(c, src, p).Key(i)
		}
	})
}
