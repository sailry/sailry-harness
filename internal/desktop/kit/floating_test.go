package kit

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestFloatingDepth(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		for _, sc := range theme.ColorSchemes() {
			tt := uitest.New(func(c *ui.Context) {
				theme.ApplyWithScheme(c, "", sc.ID, theme.Dark)
				ui.Dynamic(func() {
					p := theme.Of(c)
					ui.Row().Style(style.Size(style.Fill), style.Padding(24), style.Gap(24), style.Background(p.Sidebar)).Children(func() {
						box := func() ui.Element { return ui.Box().Style(style.Size(80, 48)) }
						Floating(c, box())
						FloatingWithTint(c, box(), .6)
						FloatingDialog(c, box())
					})
				})
			}, 336, 96, scale, "en", ui.TesterOptions{})
			im := tt.Image()
			tt.Close()
			at := func(x, y int) int {
				px := im.RGBAAt(x*int(scale), y*int(scale))
				return (int(px.R) + 2*int(px.G) + int(px.B) + 2) / 4
			}
			base := at(6, 48)
			for _, x := range []int{64, 168, 272} {
				top, body, shade := at(x, 24), at(x, 48), at(x, 74)
				if !(top > body && body > base && base > shade) {
					t.Errorf("%q at %gx, x=%d: rim=%d fill=%d pane=%d shadow=%d", sc.ID, scale, x, top, body, base, shade)
				}
			}
			if delta := at(64, 48) - at(168, 48); delta < -2 || delta > 2 {
				t.Errorf("%q at %gx: fills differ by %d", sc.ID, scale, delta)
			}
		}
	}
}

func TestPaneRimMatchesContactShadow(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		for _, clipped := range []bool{false, true} {
			draw := func(optimized bool) []byte {
				tt := uitest.New(func(c *ui.Context) {
					theme.Apply(c, "", theme.Light)
					ui.Dynamic(func() {
						p := theme.Of(c)
						ui.Row().Style(style.Size(style.Fill), style.Background(p.TitleBar), style.Padding(12)).Children(func() {
							box := ui.Box().Style(style.Size(style.Fill), style.Radius(p.RadiusLg), style.Background(p.Background))
							if clipped {
								box.Style(style.Radius(p.RadiusLg+p.Radius/2), style.Overflow(style.Clip))
							}
							if optimized {
								if clipped {
									WorkspaceRim(c, box)
								} else {
									PaneRim(p, box)
								}
							} else {
								box.Style(style.Padding(1), style.Shadow(style.BoxShadow{Y: .51, Color: Opaque(p.Backdrop()).Alpha(.025)}))
							}
						})
					})
				}, 240, 180, scale, "en", uitest.Quiet)
				defer tt.Close()
				return bytes.Clone(tt.Image().Pix)
			}
			got, want := draw(true), draw(false)
			for i, v := range got {
				if v == want[i] {
					continue
				}
				x, y := i/4%int(240*scale), i/4/int(240*scale)
				// Painting the shadow after the fill changes the blend on
				// antialiased corner pixels only. Keep straight edges exact.
				corner := (x < int(38*scale) || x >= int(202*scale)) && (y < int(38*scale) || y >= int(142*scale))
				if !clipped || !corner || max(v, want[i])-min(v, want[i]) > 2 {
					t.Fatalf("scale=%v clipped=%v at %d,%d: got %d want %d", scale, clipped, x, y, v, want[i])
				}
			}
		}
	}
}

func TestWorkspaceHairlineAtDoubleScale(t *testing.T) {
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Dynamic(func() {
			p := theme.Of(c)
			ui.Row().Style(style.Size(style.Fill), style.Padding(12), style.Background(p.TitleBar)).Children(func() {
				PaneRim(p, ui.Box().Style(style.Size(style.Fill), style.Background(p.Background), style.Radius(16)))
			})
		})
	}, 104, 72, 2, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	im := tt.Image()
	at := func(x, y int) uint8 { return im.RGBAAt(x, y).R }
	outer, fill, side, top := at(4, 72), at(104, 72), at(24, 72), at(104, 24)
	if !(outer < fill && fill < side && side < top) {
		t.Errorf("expected rising luminance at the pane rim: band=%d pane=%d side=%d top=%d", outer, fill, side, top)
	}
	// Rounded shadow coverage can differ by a single 8-bit step by axis.
	delta := int(at(104, 119)) - int(side)
	if at(25, 72) != fill || at(104, 25) != fill || at(104, 118) != fill || delta < -1 || delta > 1 {
		t.Errorf("expected a single-pixel rim: inner=%d,%d fill=%d bottom=%d side=%d", at(25, 72), at(104, 25), fill, at(104, 119), side)
	}
}

func TestLightSurfacesKeepTheirBoundsAndCastShortShadows(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		mode := ui.NewSignal(theme.Light)
		var contents [4]ui.Element
		tt := uitest.New(func(c *ui.Context) {
			ui.DynamicOn(mode.Get, func(current theme.Mode) {
				theme.Apply(c, "", current)
				ui.Dynamic(func() {
					p := theme.Of(c)
					ui.Row().Style(style.Size(style.Fill), style.Background(p.TitleBar), style.Padding(16), style.Gap(24)).Children(func() {
						for i := range contents {
							box := ui.Column().Style(style.Size(80, 48), style.Radius(12))
							switch i {
							case 0:
								PaneRim(p, box.Style(style.Background(p.Background)))
							case 1:
								CardSurface(c, box.Style(style.BorderWidth(1), style.BorderColor(p.Border)))
							case 2:
								Floating(c, box)
							case 3:
								Raised(p, box.Style(style.Background(p.Background)))
							}
							box.Children(func() { contents[i] = ui.Box().Style(style.Size(style.Fill)) })
						}
					})
				})
			})
		}, 424, 80, scale, "en", uitest.Quiet)
		bounds := func() (rects [4]ui.Rect) {
			for i, el := range contents {
				rects[i] = el.LayoutBounds()
			}
			return rects
		}
		tt.Frame()
		light := bounds()
		t.Cleanup(tt.Close)
		im := tt.Image()
		at := func(x, y int) uint8 { return im.RGBAAt(int(float32(x)*scale), int(float32(y)*scale)).R }
		ground := at(2, 40)
		for i, r := range light {
			start := 16 + i*104
			if r.W < 78 || r.H < 46 {
				t.Fatalf("%gx: box %d has no contents: %v", scale, i, r)
			}
			if v := at(start+40, 40); i != 1 && v <= ground {
				t.Errorf("%gx: box %d should lift above backdrop: %d vs %d", scale, i, v, ground)
			}
			if top, fill := at(start+40, 16), at(start+40, 20); i != 2 && top != fill {
				t.Errorf("%gx: box %d has a contrasting outline %d over %d", scale, i, top, fill)
			}
			// Sample adjacent device pixels, including at fractional zoom.
			left, row := int(float32(start)*scale), int(40*scale)
			center, bottom := int(float32(start+40)*scale), int(64*scale)
			if y := im.RGBAAt(center, bottom).R; y >= ground || ground-y > 16 {
				t.Errorf("%gx: box %d contact shadow %d over %d", scale, i, y, ground)
			}
			if i < 2 {
				right := int(float32(start+80) * scale)
				if im.RGBAAt(left-1, row).R != ground || im.RGBAAt(right, row).R != ground ||
					im.RGBAAt(center, int(16*scale)-1).R != ground {
					t.Errorf("%gx: card %d has a visible top or side outline", scale, i)
				}
				if im.RGBAAt(center, bottom+1).R != ground {
					t.Errorf("%gx: card %d casts a shadow deeper than one device pixel", scale, i)
				}
			}
		}
		for _, next := range []theme.Mode{theme.Dark, theme.Light} {
			mode.Set(next)
			tt.Frame()
			tt.Frame()
			if got := bounds(); got != light {
				t.Errorf("%gx: mode %v shifted content: %v vs %v", scale, next, got, light)
			}
		}
	}
}

func TestLightFloatingRimOnWhite(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		for _, opaque := range []bool{false, true} {
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(style.Size(style.Fill), style.Padding(16), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() { Floating(c, ui.Box().Style(style.Size(80, 48))) })
			}, 112, 80, scale, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: opaque}})
			t.Cleanup(tt.Close)
			im := tt.Image()
			sample := func(x, y int) int { return int(im.RGBAAt(x, y).R) }
			x, y := int(56*scale), int(40*scale)
			fill := sample(x, y)
			for _, edge := range []int{sample(x, int(16*scale)), sample(x, int(64*scale)-1), sample(int(16*scale), y), sample(int(96*scale)-1, y)} {
				if delta := fill - edge; delta < 15 || delta > 45 {
					t.Errorf("%gx opaque=%v: edge %d over fill %d", scale, opaque, edge, fill)
				}
			}
		}
	}
}
