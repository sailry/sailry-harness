//go:build !mygo1

package mermaid

import (
	pele "github.com/Broderick-Westrope/pele-go"
	"github.com/ELY-Open-Source/CrychicUI/diagram"
	"github.com/egoist/mygo/ui"
)

type Options = diagram.MermaidOptions

// The original component retains its own drawing. Cache only the metadata.
type scene struct{ Picture }

func newScene(p Picture, _ string) *scene { return &scene{p} }

func (p *scene) textBytes() int { return len(p.Title) + len(p.Kind) }

func (p *scene) drawable(_ *ui.Context) bool { return p.Width > 0 && p.Height > 0 }

func labelWidth(text, family string, size float32, st pele.Style) float32 {
	f := ui.Font{Family: family, Size: size, Italic: st&pele.Italic != 0}
	if st&pele.Bold != 0 {
		f.Weight = 700
	}
	w, _ := ui.ShapeText(text, f, 0).Size()
	return w
}

func (p *scene) draw(c *ui.Context, source string, o Options) (ui.Element, bool) {
	return diagram.Mermaid(c, source, o).Translate(0, 0).Scale(1, 1).Opacity(1), true
}
