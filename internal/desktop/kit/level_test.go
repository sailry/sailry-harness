package kit

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// inkRows is the ink of each device row of img across r, from 6 DIPs above
// it to 6 below: how far the row's pixels are from the color beside r's
// left, summed. The first row is device row first.
func inkRows(img *image.RGBA, scale float32, r ui.Rect) (first int, rows []float64) {
	bg := img.RGBAAt(int((r.X-3)*scale), int((r.Y+r.H/2)*scale))
	x0, x1 := int(r.X*scale), int(math.Ceil(float64((r.X+r.W)*scale)))
	first = int((r.Y - 6) * scale)
	for y := first; y < int(math.Ceil(float64((r.Y+r.H+6)*scale))); y++ {
		sum := 0.0
		for x := x0; x < x1; x++ {
			p := img.RGBAAt(x, y)
			sum += math.Abs(float64(p.R)-float64(bg.R)) + math.Abs(float64(p.G)-float64(bg.G)) + math.Abs(float64(p.B)-float64(bg.B))
		}
		rows = append(rows, sum)
	}
	return first, rows
}

// inkCentre is the height, in DIPs, of the middle of the ink in r by its
// weight: the middle of the capitals of a text of capitals, and of the
// body of ideographs.
func inkCentre(img *image.RGBA, scale float32, r ui.Rect) float64 {
	first, rows := inkRows(img, scale, r)
	var sum, weighted float64
	for i, v := range rows {
		sum += v
		weighted += v * (float64(first+i) + 0.5)
	}
	return weighted / sum / float64(scale)
}

// inkMiddle is the height, in DIPs, halfway between the ink's first row and
// its last in r: the middle of an icon, whatever is drawn inside its
// outline.
func inkMiddle(img *image.RGBA, scale float32, r ui.Rect) float64 {
	first, rows := inkRows(img, scale, r)
	peak := 0.0
	for _, v := range rows {
		peak = max(peak, v)
	}
	top, bottom := -1, -1
	for i, v := range rows {
		if v > peak/20 {
			if top < 0 {
				top = i
			}
			bottom = i
		}
	}
	return (float64(first+top) + float64(first+bottom) + 1) / 2 / float64(scale)
}

// A row's texts are level with its icon (Level): the middle of a Latin
// label's capitals and of a Chinese label's ideographs are within half a
// DIP of the icon's middle, at scale 1 and 2, in a centred row and on the
// first line of a row that wraps (LevelTop). The smaller mono detail shares
// their painted baseline; its font's ink centre can differ. Unlevelled, as
// MyGo centres the line box, they are not.
//
// The label laid out as a sweep takes it, a RichText of its span, and the
// detail, a RichText a DIP smaller in the mono font, are levelled from
// their spans (LevelSpan, LevelSpanTop): their line starts from the
// theme's 14 whatever their size. A row of another text size, as the
// transcript's at 12 and 18, has an icon 2 DIPs larger than its text and is
// 10 higher; there the capitals' baseline, a whole DIP, is up to half a
// DIP from their middle's, so the texts are within one DIP of the icon.
func testLevel(t *testing.T) {
	uitest.Parallel(t)
	row := func(c *ui.Context, key, label string, size float32, level, wrap bool) {
		p := theme.Of(c)
		height, mark := size+10, size+2
		r := ui.Row().Key(key).Style(s.Gap(8), s.MaxWidth(s.Percent(100)))
		if wrap {
			r.Style(s.Width(s.Fill), s.MinHeight(height), s.Align(s.Start))
		} else {
			r.Style(s.Height(height))
		}
		r.Children(func() {
			icon := ui.Icon(icons.Help).Style(s.FontSize(mark), s.Shrink(0), s.TextColor(p.Foreground)).Label(key + " icon")
			text := ui.Text(label).Style(s.FontSize(size), s.Shrink(0), s.TextColor(p.Foreground)).Label(key + " label")
			run := ui.Span{Text: label, Style: s.Of(s.FontSize(size), s.TextColor(p.Foreground))}
			swept := ui.Spans([]ui.Span{run}).Style(s.SingleLine(true), s.Shrink(0)).Label(key + " swept")
			span := ui.Span{Text: "HIDE", Style: s.Of(s.FontSize(size-1), s.Font("monospace"), s.TextColor(p.Foreground))}
			detail := ui.Spans([]ui.Span{span}).Style(s.SingleLine(true)).Label(key + " detail")
			switch {
			case wrap:
				// Icon centers itself in beta.14. Let the top-aligned row's
				// first line determine its center instead of the whole row.
				icon.Style(s.AlignSelf(s.Start), s.MarginTop((height-mark)/2))
				LevelTop(c, text, size, height, label)
				LevelSpanTop(c, swept, run, size, height)
				LevelSpanTop(c, detail, span, size, height)
			case level:
				Level(c, text.Style(s.SingleLine(true)), size, label)
				LevelSpan(c, swept, run, size)
				LevelSpan(c, detail, span, size)
			}
		})
	}
	for _, size := range []float32{12, 14, 18} {
		limit := 0.5
		if size != 14 {
			limit = 1
		}
		for _, scale := range []float32{1, 2} {
			t.Run(fmt.Sprintf("size=%g/scale=%g", size, scale), func(t *testing.T) {
				uitest.Parallel(t)
				for _, label := range []string{"HIDE", "田口"} {
					var plain, sweptLine, detailLine *ui.TextLayout
					tt := uitest.New(func(c *ui.Context) {
						theme.Apply(c, "", theme.Dark)
						plain = c.ShapeText(label, s.FontSize(size), 0)
						sweptLine = c.ShapeRichText([]ui.Span{{Text: label, Style: s.FontSize(size)}}, s.Attr{}, 0)
						detailLine = c.ShapeRichText([]ui.Span{{Text: "HIDE", Style: s.Of(s.FontSize(size-1), s.Font("monospace"))}}, s.Attr{}, 0)
						ui.Dynamic(func() {
							ui.Column().Style(s.Size(s.Fill), s.Background(theme.Of(c).Background), s.Padding(20), s.Gap(12)).Children(func() {
								row(c, "plain", label, size, false, false)
								row(c, "level", label, size, true, false)
								row(c, "wrap", label, size, true, true)
							})
						})
					}, 400, 160, scale, "", uitest.Quiet)
					t.Cleanup(tt.Close)
					img := tt.Image()
					at := func(name string, measure func(*image.RGBA, float32, ui.Rect) float64) float64 {
						r, ok := tt.Find(name)
						if !ok {
							t.Fatalf("no %q", name)
						}
						return measure(img, scale, r)
					}
					baseline := func(name string, layout *ui.TextLayout) float32 {
						r, ok := tt.Find(name)
						if !ok {
							t.Fatalf("no %q", name)
						}
						// Compare the baselines the renderer paints. DirectWrite rounds
						// to a device pixel; Core Text and Pango snap down and up in
						// screen coordinates, with their small whole-pixel epsilon.
						y := float64((r.Y + layout.Lines[0].Baseline) * scale)
						switch runtime.GOOS {
						case "darwin":
							y = math.Ceil(y - 1e-3)
						case "linux":
							y = math.Floor(y + 1e-3)
						default:
							y = math.Round(y)
						}
						return float32(y) / scale
					}
					var report string
					for _, key := range []string{"plain", "level", "wrap"} {
						icon, text, swept, detail := at(key+" icon", inkMiddle), at(key+" label", inkCentre), at(key+" swept", inkCentre), at(key+" detail", inkCentre)
						report += fmt.Sprintf(" %s: icon %.2f, label %+.2f, swept %+.2f, detail %+.2f;", key, icon, text-icon, swept-icon, detail-icon)
						off := max(math.Abs(text-icon), math.Abs(swept-icon), math.Abs(text-swept))
						if key != "plain" && off > limit {
							t.Errorf("size %v, scale %v, %q, %s row: icon %.2f, label %.2f, swept %.2f, detail %.2f: %.2f DIPs apart", size, scale, label, key, icon, text, swept, detail, off)
						}
						if key != "plain" {
							labelY, sweptY, detailY := baseline(key+" label", plain), baseline(key+" swept", sweptLine), baseline(key+" detail", detailLine)
							if labelY != sweptY || labelY != detailY {
								t.Errorf("size %v, scale %v, %q, %s row: baselines %.3f, %.3f, %.3f do not agree", size, scale, label, key, labelY, sweptY, detailY)
							}
						}
					}
					t.Logf("size %v, scale %v, %q:%s", size, scale, label, report)
				}
			})
		}
	}
}
