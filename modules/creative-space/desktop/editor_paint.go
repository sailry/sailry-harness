package desktop

import (
	"math"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func editorHandle(r ui.Rect) ui.Rect {
	return ui.Rect{X: r.X + r.W - 8, Y: r.Y + r.H - 8, W: 16, H: 16}
}

func editorGlyph(kind string) *ui.SVG {
	switch kind {
	case "frame":
		return icons.Square
	case "image":
		return icons.Image
	case "audio":
		return icons.Volume
	case "video":
		return icons.Video
	case "model":
		return icons.Package
	case "text":
		return icons.FileText
	default:
		return icons.File
	}
}

func boundedBody(body string, limit int) string {
	if len(body) <= limit {
		return body
	}
	for limit > 0 && !utf8.RuneStart(body[limit]) {
		limit--
	}
	return body[:limit] + "…"
}

// Route between facing sides, keeping both tangents normal to the cards.
// The three relations differ in stroke pattern as well as theme color.
func editorEdge(pt *ui.Painter, p *theme.Palette, box, a, b ui.Rect, kind string) {
	x0, y0 := box.X+a.X+a.W/2, box.Y+a.Y+a.H/2
	x1, y1 := box.X+b.X+b.W/2, box.Y+b.Y+b.H/2
	dx, dy := x1-x0, y1-y0
	var ux, uy float32
	if max(dx, -dx)-(a.W+b.W)/2 >= max(dy, -dy)-(a.H+b.H)/2 {
		ux = 1
		if dx < 0 {
			ux = -1
		}
	} else {
		uy = 1
		if dy < 0 {
			uy = -1
		}
	}
	x0, y0 = x0+ux*a.W/2, y0+uy*a.H/2
	x1, y1 = x1-ux*b.W/2, y1-uy*b.H/2
	if max(x0, x1) < box.X || max(y0, y1) < box.Y || min(x0, x1) > box.X+box.W || min(y0, y1) > box.Y+box.H {
		return
	}
	bend := ((x1-x0)*ux + (y1-y0)*uy) / 2
	path := new(ui.Path).MoveTo(x0, y0).CubeTo(x0+ux*bend, y0+uy*bend, x1-ux*bend, y1-uy*bend, x1, y1)
	ink := p.SecondaryInk()
	// Do not tessellate millions of offscreen dashes for distant nodes.
	dash := math.Abs(float64(x1-x0))+math.Abs(float64(y1-y0)) < 16000
	switch kind {
	case "reference":
		if dash {
			path.Dash(0, 5, 4)
		}
	case "derived":
		ink = p.Series(1)
		if dash {
			path.Dash(0, 10, 3, 2, 3)
		}
	case "sequence":
		ink = p.Series(0)
	}
	pt.StrokePath(path, 1.6, ink)
	pt.FillPath(new(ui.Path).MoveTo(x1, y1).LineTo(x1-8*ux+4*uy, y1-8*uy-4*ux).LineTo(x1-8*ux-4*uy, y1-8*uy+4*ux).Close(), ink)
}
