package kit

import (
	"bytes"
	"image"
	"image/draw"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestMediaMosaicLifecycle(t *testing.T) {
	white := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(white, white.Bounds(), image.White, image.Point{}, draw.Src)
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		src := ui.NewSignal[ui.ImageSource](nil)
		builds := 0
		enabled := ui.NewSignal(true)
		tt := ui.NewTester(func() {
			c := ui.Current()
			builds++
			theme.Apply(c, "", mode)
			ui.DynamicOn(enabled.Get, func(enabled bool) {
				Image(c, nil, ImageProps{
					Size: 112, Alt: "photo", MediaLoading: enabled,
					OnOpen: func() {}, OpenWhileLoading: src.Peek() != nil,
					SourceInView: func() (ui.ImageSource, *ui.VideoPlayer) { return src.Get(), nil },
				})
			})
		}, 112, 112)
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		pixels := func() []byte { return bytes.Clone(tt.Image().Pix) }
		start := pixels()
		builds = 0
		tt.Advance(250 * time.Millisecond)
		if bytes.Equal(start, pixels()) || builds != 0 {
			t.Fatalf("expected paint-only motion, got %d builds", builds)
		}
		src.Set(ui.NewBitmap(white))
		tt.Frame()
		tt.Advance(mediaReveal / 2)
		mid := pixels()
		tt.Advance(mediaReveal)
		done := pixels()
		if bytes.Equal(mid, done) || tt.FrameRequested() || tt.Timers() != 0 {
			t.Fatal("expected a finite reveal")
		}
		enabled.Set(false)
		// Replacing the tile creates a new InView reader. Its first layout
		// publishes visibility, and the next paint shows the cached source.
		tt.Frame()
		tt.Frame()
		if !bytes.Equal(done, pixels()) {
			t.Fatal("mosaic still covers the image")
		}
		enabled.Set(true)
		src.Set(nil)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		tt.Frame()
		still := pixels()
		tt.Advance(time.Second)
		tt.Frame()
		if tt.FrameRequested() || tt.Timers() != 0 || !bytes.Equal(still, pixels()) {
			t.Fatal("mosaic moves with reduced motion")
		}
		src.Set(ui.NewBitmap(white))
		tt.Frame()
		if !bytes.Equal(done, pixels()) {
			t.Fatal("reduced motion should show the image immediately")
		}
	}
}

func TestImageOpensOnlyWithVisiblePixels(t *testing.T) {
	src := ui.NewSignal[ui.ImageSource](nil)
	opens := 0
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		Image(c, nil, ImageProps{
			Size: 112, Alt: "photo", MediaLoading: true,
			OnOpen:       func() { opens++ },
			SourceInView: func() (ui.ImageSource, *ui.VideoPlayer) { return src.Get(), nil },
		})
	}, 112, 112)
	defer tt.Close()
	tt.Frame()
	click := func(want int) {
		t.Helper()
		tt.Frame()
		tt.ClickAt(ui.Point{X: 56, Y: 56})
		if opens != want {
			t.Fatalf("opened %d times, want %d", opens, want)
		}
	}
	click(0)
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	defer bitmap.ReleasePixels()
	src.Set(bitmap)
	click(1)
	src.Set(nil)
	click(1)
}

func TestMediaMosaicOutsideViewport(t *testing.T) {
	hidden := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.ScrollView().Style(s.Size(s.Fill)).Children(func() {
			ui.Show(hidden, func() { ui.Box().Style(s.Height(300), s.Shrink(0)) })
			Image(c, nil, ImageProps{Size: 112, MediaLoading: true}).Key("tile")
		})
	}, 160, 160)
	t.Cleanup(tt.Close)
	settle := func() { tt.Frame(); tt.Frame(); tt.Advance(time.Second / 5) }
	settle()
	if tt.FrameRequested() || tt.Timers() != 0 {
		t.Fatal("an offscreen tile kept the painter active")
	}
	hidden.Set(false)
	settle()
	// AnimationFrameRate schedules a timer, not an immediate refresh.
	if d, ok := tt.NextTimer(); !ok || d > time.Second/15 {
		t.Fatal("a visible tile did not start animating")
	}
	hidden.Set(true)
	settle()
	if tt.FrameRequested() || tt.Timers() != 0 {
		t.Fatal("the tile kept animating outside the viewport")
	}
}
