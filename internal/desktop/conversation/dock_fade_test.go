package conversation

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestDockFade(t *testing.T) {
	width, height := float32(320), float32(280)
	const reserve = float32(100)
	dims := ui.NewSignal([2]float32{width, height})
	tester := ui.NewTester(func() {
		c := ui.Current()
		ui.Box().Style(st.Size(st.Fill), st.Background(st.RGB(255, 255, 255))).Children(func() {
			list := ui.Box().Style(st.Width(func() float32 { return dims.Get()[0] }), st.Height(func() float32 { return dims.Get()[1] }), st.Background(st.RGB(255, 0, 0)))
			fadeUnder(c, list, list.Bounds(), reserve, true)
		})
	}, 440, 360)
	tester.Frame()
	for _, size := range [][2]float32{{320, 280}, {240, 320}, {400, 300}} {
		width, height = size[0], size[1]
		dims.Set(size)
		tester.Frame()
		image := tester.Image()
		end := height - reserve
		for _, point := range []struct {
			x, y  float32
			green int
		}{
			{20, 0, 255}, {20, headerFade, 0}, {width - scrollStrip + 2, 0, 0},
			// Whole above the dock, fading under its top, gone below that.
			{20, end - 4, 0},
			{20, end + dockFade/2, 128},
			{20, end + dockFade + 4, 255},
			{width - scrollStrip - 2, height - 4, 255},
			{width - scrollStrip + 2, height - 4, 0},
		} {
			pixel := image.RGBAAt(int(point.x), int(point.y))
			difference := int(pixel.G) - point.green
			if pixel.R != 255 || pixel.A != 255 || difference < -8 || difference > 8 || pixel.B != pixel.G {
				t.Errorf("at size %.0fx%.0f, point (%.0f,%.0f): %v, want red over white with green %d", width, height, point.x, point.y, pixel, point.green)
			}
		}
	}
	t.Run("fractional placement preserves sharp content", func(t *testing.T) {
		for _, scale := range []float32{1, 1.5, 2} {
			show := func(masked bool) *ui.Tester {
				tester := ui.NewTester(func() {
					c := ui.Current()
					ui.Box().Style(st.Size(st.Fill), st.Background(st.RGB(255, 255, 255))).Children(func() {
						list := ui.Row().Style(st.Position(st.Absolute), st.Left(10.3), st.Top(7.2), st.Width(320.35)).Style(st.Height(280.6))
						list.Children(func() {
							for i := range 321 {
								color := st.RGB(255, 0, 0)
								if i%2 == 0 {
									color = st.RGB(0, 0, 255)
								}
								ui.Box().Style(st.Width(1), st.Shrink(0), st.Height(st.Fill), st.Background(color))
							}
						})
						if masked {
							fadeUnder(c, list, list.Bounds(), reserve, true)
						}
					})
				}, 440, 360)
				tester.SetScale(scale)
				tester.Frame()
				return tester
			}
			plain, faded := show(false).Image(), show(true).Image()
			for _, area := range [][4]float32{{20, 30, 300, 150}, {318, 220, 328, 270}} {
				for y := int(area[1] * scale); y < int(area[3]*scale); y++ {
					for x := int(area[0] * scale); x < int(area[2]*scale); x++ {
						if got, want := faded.RGBAAt(x, y), plain.RGBAAt(x, y); got != want {
							t.Fatalf("scale %g, (%d,%d): copied content %v, original %v", scale, x, y, got, want)
						}
					}
				}
			}
		}
	})
}

// Compare a read-only transcript with the reference alpha mask used over
// the composer. The top of the first turn and the scroll strip stay whole.
func TestHistoryHeaderFade(t *testing.T) {
	const width = 120
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		for _, scheme := range []string{"", "nord"} {
			for _, scale := range []float32{1, 1.5, 2} {
				scrolled := false
				motion := ui.NewSignal(false)
				tt := ui.NewTester(func() {
					c := ui.Current()
					theme.ApplyWithScheme(c, "", scheme, mode)
					ui.Dynamic(func() {
						palette := theme.Of(c)
						ui.Row().Style(st.Size(st.Fill), st.Background(palette.Sidebar)).Children(func() {
							for _, reserve := range []float32{0, 20} {
								ui.Dynamic(func() {
									scrolled := motion.Get()
									row := ui.Box().Style(st.Size(width, 120), st.Background(palette.Foreground))
									fadeUnder(c, row, row.Bounds(), reserve, scrolled)
								})
							}
						})
					})
				}, 2*width, 120)
				tt.SetScale(scale)
				for _, moved := range []bool{false, true, false} {
					scrolled = moved
					motion.Set(moved)
					tt.Frame()
					img := tt.Image()
					full := img.RGBAAt(8, int(30*scale))
					if got := img.RGBAAt(int((width-scrollStrip+1)*scale), 0); got != full {
						t.Fatalf("mode %v at %gx, scroll bar tinted: %v", mode, scale, got)
					}
					if got := img.RGBAAt(8, 0); scrolled && got == full || !scrolled && got != full {
						t.Fatalf("mode %v at %gx, scrolled=%v, first row: %v", mode, scale, scrolled, got)
					}
					for y := 0; y <= int((headerFade+1)*scale); y++ {
						got, want := img.RGBAAt(8, y), img.RGBAAt(int(width*scale)+8, y)
						// The sampled gradient approximates the reference curve.
						if d := int(got.G) - int(want.G); d < -10 || d > 10 {
							t.Fatalf("mode %v at %gx, y=%d, faded %v, reference %v", mode, scale, y, got, want)
						}
					}
				}
			}
		}
	}
}
