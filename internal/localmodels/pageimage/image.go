// Package pageimage decodes bounded page pixels independently of inference.
package pageimage

import (
	"image"
	"image/draw"
)

// RGB is a packed 8-bit RGB image, three bytes per pixel in row order.
type RGB struct {
	W, H int
	Pix  []uint8
}

// NewRGB returns a black image.
func NewRGB(w, h int) *RGB { return &RGB{W: w, H: h, Pix: make([]uint8, w*h*3)} }

// FromImage converts a decoded image to 8-bit RGB, dropping alpha without
// blending.
func FromImage(source image.Image) *RGB {
	bounds := source.Bounds()
	nrgba := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(nrgba, nrgba.Bounds(), source, bounds.Min, draw.Src)
	out := NewRGB(bounds.Dx(), bounds.Dy())
	for index := 0; index < out.W*out.H; index++ {
		copy(out.Pix[index*3:index*3+3], nrgba.Pix[index*4:index*4+3])
	}
	return out
}

const (
	MaxImagePixels = 40_000_000
	MaxImageSide   = 16_384
)
