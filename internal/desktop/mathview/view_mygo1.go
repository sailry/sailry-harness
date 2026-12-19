//go:build mygo1

package mathview

import (
	"cmp"
	"math"

	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (r *Renderer) InlineMath(source string, size float32) (markdown.InlineObject, bool) {
	if r == nil || math.IsNaN(float64(size)) || math.IsInf(float64(size), 0) {
		return markdown.InlineObject{}, false
	}
	if size <= 0 {
		size = 16
	}
	box, err := r.layout(formula{source, untie.Inline, size})
	if err != nil {
		return markdown.InlineObject{}, false
	}
	b := box.Bounds()
	ascent := max(0, -b.Y)
	return markdown.InlineObject{
		Width:  b.Width,
		Height: ascent,
		Depth:  max(0, b.Height+b.Y),
		Draw: func(p *ui.Painter, rect ui.Rect) {
			baseline := untie.Point{X: rect.X - b.X, Y: rect.Y + ascent}
			paint(p, rect, box, render.Transform{Scale: 1, Offset: baseline})
		},
	}, true
}

// Display runs inside the Markdown block builder. MyGo 1 attaches new
// elements to the current builder rather than to an explicit context.
func Display(_ *ui.Context, r *Renderer, source string) {
	if r == nil {
		ui.Text(source)
		return
	}
	const size = 24
	box, err := r.layout(formula{source, untie.Display, size})
	if err != nil {
		ui.Text(source).Selectable().Label(cmp.Or(source, "Math formula")).Value(source).Tooltip(err.Error()).
			Style(style.Width(style.Fill), style.FontSize(size), style.TextColor(style.Palette.Danger))
		return
	}
	b := box.Bounds()
	label := cmp.Or(box.Alt.Speech, box.Alt.Text, source, "Math formula")
	ui.Box().Role(ui.RoleImage).Label(label).Value(source).
		Style(style.Width(style.Fill), style.Height(max(1, b.Height))).
		Draw(func(p *ui.Painter, rect ui.Rect) {
			// Cap the fitting area at the natural bounds: short formulas
			// stay at the start edge and wide ones shrink proportionally.
			viewport := untie.Rect{X: rect.X, Y: rect.Y, Width: min(rect.W, b.Width), Height: rect.H}
			if tr, err := render.Fit(box, viewport, render.FitOptions{}); err == nil {
				paint(p, rect, box, tr)
			}
		})
}
