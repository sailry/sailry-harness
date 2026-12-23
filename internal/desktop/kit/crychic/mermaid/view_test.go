package mermaid

import (
	"bytes"
	"image/color"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDrawFitsAndTracksTheme(t *testing.T) {
	var p Picture
	var mounts int
	light, dark := ui.LightTheme(), ui.DarkTheme()
	light.Surface, dark.Surface = s.RGB(43, 72, 117), s.RGB(193, 110, 82)
	tt := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		c.SetThemes(light, dark)
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.Effect(func() {
				var ok bool
				p, ok = PictureOf(c, checkout)
				if !ok {
					t.Fatal("no metadata")
				}
			})
			if _, ok := Draw(c, checkout, Options{}); !ok {
				t.Fatal("no diagram")
			}
		})
	}, 480, 220)
	t.Cleanup(tt.Close)
	check := func(width float32, theme *ui.Theme) {
		t.Helper()
		n, ok := tt.AccessByRole(ui.RoleImage, "Cart & checkout")
		if !ok || n.Bounds.W != width || math.Abs(float64(n.Bounds.H-width*p.Height/p.Width)) > 1 {
			t.Fatalf("image bounds: %+v, natural: %+v, width: %v", n.Bounds, p, width)
		}
		img := tt.Image()
		var surface, ink int
		for y := range int(n.Bounds.H) {
			for x := range int(n.Bounds.W) {
				c := img.RGBAAt(x, y)
				if c == (color.RGBA{theme.Surface.R, theme.Surface.G, theme.Surface.B, 255}) {
					surface++
				}
				if c == (color.RGBA{theme.Text.R, theme.Text.G, theme.Text.B, 255}) {
					ink++
				}
			}
		}
		if surface < 100 || ink == 0 {
			t.Fatalf("missing node fill or labels: surface=%d ink=%d", surface, ink)
		}
	}
	tt.Frame()
	check(p.Width, light)
	tt.SetDark(true)
	check(p.Width, dark)
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked diagram reads: %v", reads)
	}
	tt.Resize(120, 220)
	check(120, dark)
	tt.Frame()
	before := tt.Stats().Frames
	tt.Advance(10 * time.Second)
	if mounts != 1 || tt.FrameRequested() || tt.Stats().Frames != before {
		t.Fatal("diagram remounted or animated at rest")
	}
}

func TestDrawKeepsLastGoodImage(t *testing.T) {
	const source = "flowchart LR\n One --> Two"
	base := ui.LightTheme()
	base.FontSize = 14
	look := ui.NewSignal(base)
	// Seed the two possible failures without relying on missing system fonts.
	rejected := layoutKey{source, base.Font, 18}
	broken := layoutKey{source, base.Font, 20}
	pictures.Lock()
	pictures.m[rejected] = nil
	pictures.m[broken] = newScene(Picture{Width: 123, Height: 45}, "not an SVG")
	pictures.Unlock()
	t.Cleanup(func() {
		pictures.Lock()
		delete(pictures.m, rejected)
		delete(pictures.m, broken)
		pictures.Unlock()
	})
	var box ui.Element
	tt := ui.NewTester(func() {
		ui.Themed(look).Style(s.Width(s.Fill)).Children(func() {
			var ok bool
			box, ok = Draw(ui.Current(), source, Options{})
			if !ok {
				t.Fatal("initial diagram did not mount")
			}
		})
	}, 520, 200)
	t.Cleanup(tt.Close)
	bounds, pixels := box.LayoutBounds(), bytes.Clone(tt.Image().Pix)
	for _, size := range []float32{18, 20, 26} {
		next := *base
		next.FontSize = size
		look.Set(&next)
		tt.Frame()
		if tt.FrameRequested() {
			tt.Frame() // A new natural size needs one local layout pass.
		}
		if size == 26 {
			if box.LayoutBounds().W <= bounds.W || bytes.Equal(pixels, tt.Image().Pix) {
				t.Fatalf("diagram did not recover: before=%v after=%v same=%v", bounds, box.LayoutBounds(), bytes.Equal(pixels, tt.Image().Pix))
			}
		} else if bounds != box.LayoutBounds() || !bytes.Equal(pixels, tt.Image().Pix) {
			t.Fatalf("lost last valid diagram at %v", size)
		}
	}
}

func TestDrawLabelsAndFallback(t *testing.T) {
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Children(func() {
			Draw(c, checkout, Options{Label: "Order"})
			Draw(c, "flowchart LR\n A --> B", Options{})
			if _, ok := Draw(c, "flowchart LR\n A -->", Options{Failed: "failed"}); ok {
				t.Fatal("accepted broken diagram")
			}
		})
	}, 500, 400)
	t.Cleanup(tt.Close)
	for _, name := range []string{"Order", "flowchart"} {
		if _, ok := tt.AccessByRole(ui.RoleImage, name); !ok {
			t.Fatalf("no image named %q", name)
		}
	}
	if tt.HasText("failed") {
		t.Fatal("built an error surface instead of returning control to Markdown")
	}
}
