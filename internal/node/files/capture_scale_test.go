package files

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/image/draw"
)

func captureFixture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		x, y := i/4%w, i/4/w
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(x/8), byte(y/4), byte(x*y>>9), 255
	}
	return img
}

func BenchmarkCaptureScale(b *testing.B) {
	for _, size := range []image.Point{{1920, 1080}, {2880, 1800}} {
		b.Run(size.String(), func(b *testing.B) {
			src := captureFixture(size.X, size.Y)
			b.Run("decoded", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, _, _, _, err := EncodePreparedImage(src); err != nil {
						b.Fatal(err)
					}
				}
			})
			var buf bytes.Buffer
			if err := png.Encode(&buf, src); err != nil {
				b.Fatal(err)
			}
			b.Run("png", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, _, _, err := PrepareCapture(buf.Bytes()); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

// BenchmarkCaptureResize isolates the temporary working set from the source,
// destination and codecs. BenchmarkCaptureScale covers the full operation.
func BenchmarkCaptureResize(b *testing.B) {
	for _, size := range []image.Point{{1920, 1080}, {2880, 1800}} {
		b.Run(size.String(), func(b *testing.B) {
			src := captureFixture(size.X, size.Y)
			width := min(protocol.MAX_IMAGE_SIDE, size.X)
			height := int(float64(size.Y) * (float64(width) / float64(size.X)))
			dst := image.NewNRGBA(image.Rect(0, 0, width, height))
			reference := image.NewNRGBA(dst.Rect)
			original := func() { draw.BiLinear.Scale(reference, reference.Bounds(), src, src.Bounds(), draw.Src, nil) }
			original()
			scalePrepared(dst, src)
			if !bytes.Equal(reference.Pix, dst.Pix) {
				b.Fatal("different pixels")
			}
			b.Run("bilinear", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					original()
				}
			})
			b.Run("scanlines", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					scalePrepared(dst, src)
				}
			})
		})
	}
}

func TestCaptureScaleMatchesBiLinear(t *testing.T) {
	bounds := image.Rect(7, 5, 294, 198)
	rng := rand.New(rand.NewPCG(1, 2))
	fill := func(pix []byte) {
		for i := range pix {
			pix[i] = byte(rng.Uint32())
		}
	}
	rgba := image.NewRGBA(bounds)
	fill(rgba.Pix)
	for i := 3; i < len(rgba.Pix); i += 4 {
		rgba.Pix[i] = 255
	}
	alpha := image.NewNRGBA(bounds)
	fill(alpha.Pix)
	gray := image.NewGray(bounds)
	fill(gray.Pix)
	deep := image.NewNRGBA64(bounds)
	fill(deep.Pix)
	palette := image.NewPaletted(bounds, color.Palette{color.Black, color.White, color.Transparent})
	for i := range palette.Pix {
		palette.Pix[i] = byte(rng.IntN(3))
	}
	sources := []image.Image{rgba, alpha, deep, gray, palette, alpha.SubImage(image.Rect(21, 11, 202, 180))}
	for _, ratio := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio440} {
		yuv := image.NewYCbCr(bounds, ratio)
		fill(yuv.Y)
		fill(yuv.Cb)
		fill(yuv.Cr)
		sources = append(sources, yuv)
	}
	for _, src := range sources {
		for _, size := range []image.Point{{1, 1}, {37, 23}, {128, 96}, {93, 113}, src.Bounds().Size()} {
			want := image.NewNRGBA(image.Rectangle{Max: size})
			got := image.NewNRGBA(want.Bounds())
			draw.BiLinear.Scale(want, want.Bounds(), src, src.Bounds(), draw.Src, nil)
			scalePrepared(got, src)
			if !bytes.Equal(want.Pix, got.Pix) {
				for i, v := range want.Pix {
					if got.Pix[i] != v {
						t.Fatalf("%T at size %v: byte %d was %d, want %d", src, size, i, got.Pix[i], v)
					}
				}
			}
		}
	}
}

func TestPreparedJPEGMatchesWhiteComposite(t *testing.T) {
	for _, transparent := range []bool{false, true} {
		picture := image.NewNRGBA(image.Rect(0, 0, 213, 97))
		for i := 0; i < len(picture.Pix); i += 4 {
			alpha := byte(255)
			if transparent {
				alpha = byte(i >> 2)
			}
			picture.Pix[i], picture.Pix[i+1], picture.Pix[i+2], picture.Pix[i+3] = byte(i), byte(i>>6), byte(i>>7), alpha
		}
		before := bytes.Clone(picture.Pix)
		opaque := image.NewRGBA(picture.Bounds())
		draw.Draw(opaque, opaque.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(opaque, opaque.Bounds(), picture, image.Point{}, draw.Over)
		var want bytes.Buffer
		if err := jpeg.Encode(&want, opaque, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		mime, encoded, err := encodePreparedImage(picture, "jpeg")
		if err != nil || mime != "image/jpeg" || !bytes.Equal(want.Bytes(), encoded) || !bytes.Equal(picture.Pix, before) {
			t.Fatalf("JPEG mismatch or modified source with transparency=%t: %v", transparent, err)
		}
	}
}
