//go:build mygo1

package kit

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestImageViewerNativeInteractions(t *testing.T) {
	var v Viewer[string]
	var c *ui.Context
	photo := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 800, 600)))
	loads := 0
	tt := ui.NewTester(func() {
		c = ui.Current()
		theme.Apply(c, "", theme.Light)
		SetDemo(c, true)
		ImageGroup(c, ui.Row(), &v, []string{"one", "two"}, func(i int, title string) (ui.ImageSource, ImageProps) {
			return photo, ImageProps{Size: 64, Alt: title}
		})
		ImageViewer(c, &v, func(name string) ViewerItem {
			loads++
			return ViewerItem{Source: photo, Name: name}
		}, nil)
	}, 800, 600)
	t.Cleanup(tt.Close)
	tt.ClickAt(ui.Point{X: 96, Y: 32})
	tt.Advance(time.Second)
	if !v.Open || !TakeModal(c) || !tt.HasExactText("2 / 2") {
		t.Fatalf("second image did not open: open=%v texts=%v", v.Open, tt.Texts())
	}
	center := ui.Point{X: 400, Y: 300}
	tt.ClickAt(center)
	tt.Key(0, ui.KeyLeft)
	tt.Advance(time.Second)
	if !v.Open || !tt.HasExactText("1 / 2") || loads != 2 {
		t.Fatalf("gallery did not step: open=%v loads=%d texts=%v", v.Open, loads, tt.Texts())
	}
	tt.Key(ui.Shift, ui.KeyEqual)
	if !tt.HasExactText("125%") {
		t.Fatalf("zoom key: %v", tt.Texts())
	}
	tt.Scroll(center, 0, -10)
	if v.Zoom <= 1.25 {
		t.Fatal("wheel did not zoom in")
	}
	tt.Pinch(center, 2)
	tt.Drag(center, ui.Point{X: 420, Y: 330})
	if v.Zoom <= 2.5 || v.X != 20 || v.Y != 30 || loads != 2 {
		t.Fatalf("pan/zoom unexpectedly changed playback: zoom=%g pan=%g,%g loads=%d", v.Zoom, v.X, v.Y, loads)
	}
	tt.Key(0, ui.Key0)
	tt.ClickAt(ui.Point{X: 5, Y: 5})
	if v.Open || v.Images != nil || TakeModal(c) {
		t.Fatal("outside click retained the gallery")
	}
	v.Show([]string{"one"}, 0)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if v.Open || v.Images != nil || TakeModal(c) {
		t.Fatal("Escape retained the gallery")
	}
	if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("untracked=%v, owned writes=%v", tt.Untracked(), tt.OwnedWrites())
	}
}
