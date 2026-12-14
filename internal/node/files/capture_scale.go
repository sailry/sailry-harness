package files

import (
	"image"
	"image/color"
	"math"

	xdraw "golang.org/x/image/draw"
)

// A destination pixel sees a triangular filter centered on the corresponding
// source coordinate. Keep the multiplications and normalization separate to
// match xdraw.BiLinear's rounding, including on machines with fused operations.
type tentSpan struct {
	first   int
	weights []float64
	inv     float64
}

func tentSpans(src, dst int) []tentSpan {
	step := float64(src) / float64(dst)
	radius := max(1, step)
	inverse := 1 / radius
	spans := make([]tentSpan, dst)
	weights := make([]float64, 0, 2*src+dst)
	for i := range spans {
		center := float64((float64(i)+0.5)*step) - 0.5
		start := len(weights)
		first := max(0, int(math.Floor(center-radius)))
		end := min(src, int(math.Ceil(center+radius)))
		total := 0.0
		for j := first; j < end; j++ {
			w := 1 - float64(math.Abs(center-float64(j))*inverse)
			if w <= 0 {
				if len(weights) == start {
					first++
				}
				continue
			}
			total += w
			weights = append(weights, w)
		}
		spans[i] = tentSpan{first, weights[start:], 1 / total}
	}
	return spans
}

type linearPixel struct{ r, g, b, a float64 }

// scalePrepared applies the same horizontal and vertical filters as BiLinear,
// keeping only the rows still needed by the next output scanline. The scratch
// belongs to one call and holds no image data after the call returns.
func scalePrepared(dst *image.NRGBA, src image.Image) {
	b := src.Bounds()
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	s, ok := src.(image.RGBA64Image)
	if !ok || w > b.Dx() || h > b.Dy() || max(b.Dx(), b.Dy()) > 32768 {
		xdraw.BiLinear.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
		return
	}
	xs, ys := tentSpans(b.Dx(), w), tentSpans(b.Dy(), h)
	depth := 0
	for _, band := range ys {
		depth = max(depth, len(band.weights))
	}
	rows := make([]linearPixel, w*depth)
	acc := make([]linearPixel, w)
	last := -1
	for y, band := range ys {
		clear(acc)
		for k, weight := range band.weights {
			sy := band.first + k
			offset := (sy % depth) * w
			row := rows[offset : offset+w]
			if sy > last {
				filterRow(row, s, b.Min.X, b.Min.Y+sy, xs)
				last = sy
			}
			for x, p := range row {
				acc[x].r += float64(p.r * weight)
				acc[x].g += float64(p.g * weight)
				acc[x].b += float64(p.b * weight)
				acc[x].a += float64(p.a * weight)
			}
		}
		for x, p := range acc {
			pack := func(v float64) uint16 { return uint16(float64((v*band.inv)*65535) + 0.5) }
			dst.SetRGBA64(x, y, color.RGBA64{R: pack(min(p.r, p.a)), G: pack(min(p.g, p.a)), B: pack(min(p.b, p.a)), A: pack(p.a)})
		}
	}
}

func filterRow(dst []linearPixel, src image.RGBA64Image, start, y int, spans []tentSpan) {
	var pixels []byte
	var straight bool
	switch rgba := src.(type) {
	case *image.NRGBA:
		i := rgba.PixOffset(start, y)
		pixels = rgba.Pix[i : i+4*rgba.Rect.Dx()]
		straight = true
	case *image.RGBA:
		i := rgba.PixOffset(start, y)
		pixels = rgba.Pix[i : i+4*rgba.Rect.Dx()]
	}
	for x, span := range spans {
		var sum linearPixel
		for k, weight := range span.weights {
			sx := span.first + k
			var p color.RGBA64
			if pixels != nil {
				v := pixels[4*sx : 4*sx+4]
				if straight {
					r, g, b, a := (color.NRGBA{R: v[0], G: v[1], B: v[2], A: v[3]}).RGBA()
					p = color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: uint16(a)}
				} else {
					p = color.RGBA64{R: uint16(v[0]) * 257, G: uint16(v[1]) * 257, B: uint16(v[2]) * 257, A: uint16(v[3]) * 257}
				}
			} else {
				p = src.RGBA64At(start+sx, y)
			}
			sum.r += float64(float64(p.R) * weight)
			sum.g += float64(float64(p.G) * weight)
			sum.b += float64(float64(p.B) * weight)
			sum.a += float64(float64(p.A) * weight)
		}
		n := span.inv / 65535
		dst[x] = linearPixel{sum.r * n, sum.g * n, sum.b * n, sum.a * n}
	}
}
