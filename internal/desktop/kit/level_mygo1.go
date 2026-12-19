//go:build mygo1

package kit

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// System capitals are about 0.7 em high; ideographs have a similar center.
// A whole-DIP baseline avoids device-pixel snapping at integer scales.
const capHeight = 0.7

func capBaseline(size float32) float32 {
	return float32(math.Round(float64(capHeight * size / 2)))
}

// Level centers a label's capitals with the icons of its row.
func Level(c *ui.Context, e ui.Element, size float32, label string) ui.Element {
	return levelLine(c, e, size, 0, func() *ui.TextLayout { return c.ShapeText(label, s.FontSize(size), 0) })
}

// LevelTop aligns a wrapping label's first line with the icons of a row
// whose first line occupies height DIPs.
func LevelTop(c *ui.Context, e ui.Element, size, height float32, label string) ui.Element {
	return levelLine(c, e, size, height, func() *ui.TextLayout { return c.ShapeText(label, s.FontSize(size), 0) })
}

// LevelSpan aligns a single span with a label of size, even if the span's
// own font and size differ. Its line starts with the theme's strut.
func LevelSpan(c *ui.Context, e ui.Element, span ui.Span, size float32) ui.Element {
	return LevelSpanTop(c, e, span, size, 0)
}

// LevelSpanTop is LevelTop for a paragraph made of a span.
func LevelSpanTop(c *ui.Context, e ui.Element, span ui.Span, size, height float32) ui.Element {
	return levelLine(c, e, size, height, func() *ui.TextLayout { return c.ShapeRichText([]ui.Span{span}, s.Attr{}, 0) })
}

// Shape with the window's own text system so fallback fonts contribute to
// the measured baseline. The style binding lives with the element and only
// reshapes when the font or locale changes, not on every frame.
func levelLine(c *ui.Context, e ui.Element, size, height float32, shape func() *ui.TextLayout) ui.Element {
	return e.Style(s.Dynamic(func() s.Attr {
		_ = c.Theme()
		_ = c.Locale()
		line := shape().Lines[0]
		if height == 0 {
			dy := capBaseline(size) - (line.Baseline - line.Height/2)
			return s.Margin(dy, 0, -dy, 0)
		}
		top := height/2 + capBaseline(size) - line.Baseline
		return s.Margin(top, 0, max(height-top-line.Height, 0), 0)
	}))
}
