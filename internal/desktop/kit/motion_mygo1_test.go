//go:build mygo1

package kit

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A session keeps a stable mark across apps.
func TestIdentityMatchesReference(t *testing.T) {
	uitest.Parallel(t)
	if shape, tint := identity("agent-7"); shape != 2 || tint != 0 {
		t.Fatalf("identity(agent-7) = %d, %d; want 2, 0", shape, tint)
	}
	seen := map[[2]int]bool{}
	for i := range 256 {
		shape, tint := identity(fmt.Sprintf("agent-%d", i))
		seen[[2]int{shape, tint}] = true
	}
	if len(seen) <= 32 {
		t.Fatalf("only %d identities", len(seen))
	}
	// A tile without a glyph shows its name's initial, and its tint alone
	// for a name not given yet.
	t.Run("tile", func(t *testing.T) {
		uitest.Parallel(t)
		name := ui.NewSignal("Alpha")
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Dynamic(func() { Tile(c, name.Get(), nil) })
		}, 100, 100, "")
		t.Cleanup(tt.Close)
		if !tt.HasText("A") {
			t.Fatalf("no initial: %q", tt.Texts())
		}
		name.Set("")
		tt.Frame()
		if tt.HasText("A") || len(tt.Texts()) != 0 {
			t.Errorf("a tile without a name shows %q", tt.Texts())
		}
	})
}

// A row's sweep animates the texts given to it, at FPS, and none with
// Reduce Motion; a row that gives it none asks for no frame.
func TestSweepSharesRow(t *testing.T) {
	uitest.Parallel(t)
	give := ui.NewSignal(true)
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() {
			enabled := give.Get()
			var sw Sweep
			row := ui.Row().Style(s.Gap(8))
			row.Children(func() {
				ui.Text("Read")
				if enabled {
					sw.Text(c, ui.Text("Read").Style(s.FontSize(14)), ui.Span{Text: "Read", Style: s.Of(s.FontSize(14))})
					sw.Text(c, ui.Text("main.go").Style(s.Font("monospace")), ui.Span{Text: "main.go", Style: s.Of(s.Font("monospace"), s.FontSize(13))})
				}
			})
			sw.Frame(row)
		})
	}, 400, 100, uitest.Scale, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	// Outside these two labels the sweep waits on Painter.RepaintAfter, which
	// is a timer, not a display refresh. Let its own wake reach a label.
	for elapsed := time.Duration(0); !motionDue(tt) && elapsed < sweepPeriod; elapsed += 26 * time.Millisecond {
		tt.Advance(10 * time.Millisecond)
	}
	if !motionDue(tt) {
		t.Fatal("the sweep asks for no frame")
	}
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true, ReduceMotion: true})
	tt.Frame()
	// A previously armed RepaintAfter may fire once; it must not be renewed.
	tt.Advance(sweepPeriod)
	if motionDue(tt) || tt.Timers() != 0 || motionPaints(tt, sweepPeriod) != 0 {
		t.Error("the sweep moves with Reduce Motion")
	}
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	give.Set(false)
	tt.Frame()
	tt.Advance(sweepPeriod)
	if motionDue(tt) || tt.Timers() != 0 || motionPaints(tt, sweepPeriod) != 0 {
		t.Error("a row without texts in its sweep animates")
	}

	t.Run("level with the icon", testLevel)

	// The band lights only the pixels the still text has: its glyphs sit
	// exactly on the text's, in another font and at every text size of a
	// row (below, at and above the theme's 14, the strut of the band's
	// line), wherever the row lands on the pixel grid. The label is a
	// RichText of its span, as Text asks; a plain text agrees with the
	// band at the theme's own size.
	t.Run("band on the glyphs", func(t *testing.T) {
		uitest.Parallel(t)
		label, detail := "Search", `"--muted-foreground" in src/styles/`
		for _, tc := range []struct {
			size  float32
			plain bool
		}{{12, false}, {14, false}, {14, true}, {18, false}} {
			for _, scale := range []float32{1, 1.5, 2} {
				t.Run(fmt.Sprintf("size=%g/plain=%v/scale=%g", tc.size, tc.plain, scale), func(t *testing.T) {
					uitest.Parallel(t)
					size := tc.size
					for _, pad := range []float32{20, 20.2, 20.45, 20.7, 20.95} {
						asMask := ui.NewSignal(true)
						tt := uitest.New(func(c *ui.Context) {
							theme.Apply(c, "", theme.Dark)
							p := theme.Of(c)
							ui.Dynamic(func() {
								labelColor, detailColor := p.MutedForeground, p.MutedForeground.Alpha(0.65)
								if asMask.Get() {
									labelColor, detailColor = p.Foreground, p.Foreground
								}
								ui.Column().Style(s.Size(s.Fill), s.Background(p.Background), s.Padding(pad)).Children(func() {
									var sw Sweep
									row := ui.Row().Style(s.Gap(8))
									row.Children(func() {
										text := ui.Span{Text: label, Style: s.Of(s.FontSize(size), s.TextColor(labelColor))}
										if tc.plain {
											sw.Text(c, ui.Text(label).Style(s.FontSize(size), s.SingleLine(true), s.Shrink(0), s.TextColor(labelColor)), text)
										} else {
											sw.Text(c, ui.Spans([]ui.Span{text}).Style(s.SingleLine(true), s.Shrink(0)), text)
										}
										span := ui.Span{Text: detail, Style: s.Of(s.Font("monospace"), s.FontSize(size-1), s.TextColor(detailColor))}
										sw.Text(c, ui.Spans([]ui.Span{span}).Style(s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)), span)
									})
									sw.Frame(row)
								})
							})
						}, 700, 80, scale, "", uitest.Quiet)
						t.Cleanup(tt.Close)
						mask := append([]byte(nil), tt.Image().Pix...)
						asMask.Set(false)
						tt.Frame()
						pix := append([]byte(nil), tt.Image().Pix...)
						tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
						lit, spill := 0, 0
						for range 40 {
							tt.Advance(34 * time.Millisecond)
							now := tt.Image().Pix
							for o := 0; o+3 < len(pix); o += 4 {
								if now[o] == pix[o] && now[o+1] == pix[o+1] && now[o+2] == pix[o+2] {
									continue
								}
								lit++
								if mask[o] == mask[0] && mask[o+1] == mask[1] && mask[o+2] == mask[2] {
									spill++
								}
							}
						}
						if lit == 0 || spill != 0 {
							t.Errorf("size %v (plain text %v), scale %v, inset %v: the band lit %d pixels, %d of them beside the text's glyphs", size, tc.plain, scale, pad, lit, spill)
						}
					}
				})
			}
		}
	})
}
