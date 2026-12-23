package composer

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewImageTracksVisibleSource(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	red := color.RGBA{R: 245, A: 255}
	draw.Draw(img, img.Bounds(), image.NewUniform(red), image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(img)
	defer bitmap.ReleasePixels()
	ready := ui.NewSignal(false)
	scroll := ui.NewScrollState()
	var s OverviewState
	var readers, reads int
	o := &Overview{ResolveThumbnail: func(id string, detail bool) *conversation.Image {
		reads++
		readers++
		ui.OnCleanup(func() { readers-- })
		if ready.Get() {
			return &conversation.Image{ID: id, Source: bitmap}
		}
		return nil
	}}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.ScrollView().Style(style.Size(style.Fill)).TrackScroll(scroll).Children(func() {
			ui.Dynamic(func() {
				tile := ui.Box().Style(style.Size(64), style.Shrink(0))
				s.overviewThumbnail(c, o, OverviewAsset{ID: "photo"}, tile)
			})
			ui.Box().Style(style.Height(300), style.Shrink(0))
		})
	}, 180, 100, 1, "en", uitest.Quiet)
	defer tt.Close()
	tt.Frame()
	if readers != 1 || tt.Image().RGBAAt(24, 24) == red {
		t.Fatal("visible tile did not start with a pending reader")
	}
	ready.Set(true)
	tt.Frame()
	if readers != 1 || tt.Image().RGBAAt(24, 24) != red {
		t.Fatal("visible tile did not replace its fallback with the loaded image")
	}
	scroll.ScrollTo(0, 120)
	tt.Frame()
	tt.Frame()
	previous := reads
	ready.Set(false)
	tt.Frame()
	if readers != 0 || reads != previous {
		t.Fatal("an offscreen tile retained its reader")
	}
	scroll.ScrollTo(0, 0)
	tt.Frame()
	tt.Frame()
	if readers != 1 || tt.Image().RGBAAt(24, 24) == red {
		t.Fatal("returning tile did not resolve its current source")
	}
}
