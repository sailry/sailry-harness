//go:build !mygo1

package kit

import (
	"bytes"
	"image"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestMediaMosaicLifecycle(t *testing.T) {
	white := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(white, white.Bounds(), image.White, image.Point{}, draw.Src)
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		var src ui.ImageSource
		builds := 0
		enabled := true
		tt := ui.NewTester(func(c *ui.Context) {
			builds++
			theme.Apply(c, "", mode)
			Image(c, nil, ImageProps{
				Size: 112, Alt: "photo", MediaLoading: enabled,
				OnOpen: func() {}, OpenWhileLoading: src != nil,
				SourceInView: func() (ui.ImageSource, *ui.VideoPlayer) { return src, nil },
			})
		}, 112, 112)
		tt.Frame()
		tt.Frame()
		pixels := func() []byte { return bytes.Clone(tt.Image().Pix) }
		start := pixels()
		builds = 0
		tt.Advance(250 * time.Millisecond)
		if bytes.Equal(start, pixels()) || builds != 0 {
			t.Fatalf("expected paint-only motion, got %d builds", builds)
		}
		src = ui.NewBitmap(white)
		tt.Frame()
		tt.Advance(mediaReveal / 2)
		mid := pixels()
		tt.Advance(mediaReveal)
		done := pixels()
		if bytes.Equal(mid, done) || tt.FramePending() {
			t.Fatal("expected a finite reveal")
		}
		enabled = false
		tt.Frame()
		if !bytes.Equal(done, pixels()) {
			t.Fatal("mosaic still covers the image")
		}
		enabled = true
		src = nil
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		still := pixels()
		tt.Advance(time.Second)
		tt.Frame()
		if tt.FramePending() || !bytes.Equal(still, pixels()) {
			t.Fatal("mosaic moves with reduced motion")
		}
		src = ui.NewBitmap(white)
		tt.Frame()
		if !bytes.Equal(done, pixels()) {
			t.Fatal("reduced motion should show the image immediately")
		}
	}
}

func TestMediaMosaicOutsideViewport(t *testing.T) {
	hidden := true
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Scroll(c).Fill().Children(func() {
			if hidden {
				ui.Box(c).Height(300).Shrink(0)
			}
			Image(c.Key("tile"), nil, ImageProps{Size: 112, MediaLoading: true})
		})
	}, 160, 160)
	settle := func() { tt.Frame(); tt.Frame(); tt.Advance(time.Second / 5) }
	settle()
	if tt.FramePending() {
		t.Fatal("an offscreen tile kept the painter active")
	}
	hidden = false
	settle()
	if !tt.FramePending() {
		t.Fatal("a visible tile did not start animating")
	}
	hidden = true
	settle()
	if tt.FramePending() {
		t.Fatal("the tile kept animating outside the viewport")
	}
}
