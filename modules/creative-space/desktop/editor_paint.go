package desktop

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func editorHandle(r ui.Rect) ui.Rect {
	return ui.Rect{X: r.X + r.W - 8, Y: r.Y + r.H - 8, W: 16, H: 16}
}

func (e *editor) paint(c *ui.Context, stage ui.Element, p *theme.Palette, canvas *model.Canvas, hover string) {
	// Build UI only for visible nodes. Retain offscreen coordinates only
	// for edge endpoints, since a line may cross the whole viewport.
	var endpoints map[string]ui.Rect
	if len(canvas.Edges) != 0 {
		endpoints = make(map[string]ui.Rect, min(len(canvas.Nodes), 2*len(canvas.Edges)))
		for _, edge := range canvas.Edges {
			endpoints[edge.From], endpoints[edge.To] = ui.Rect{}, ui.Rect{}
		}
	}
	type visibleNode struct {
		n        *model.Node
		r        ui.Rect
		selected bool
	}
	var frames, cards []visibleNode
	var handles []ui.Rect
	var drop ui.Rect
	d := e.drag
	marquee := d != nil && d.marquee && d.moved
	for i := range canvas.Nodes {
		n := &canvas.Nodes[i]
		r := e.rect(*n)
		if _, ok := endpoints[n.ID]; ok {
			endpoints[n.ID] = r
		}
		if r.X+r.W <= 0 || r.Y+r.H <= 0 || r.X >= float32(e.width) || r.Y >= float32(e.height) {
			continue
		}
		frame := n.Kind == "frame"
		selected := e.selected[n.ID]
		if marquee {
			selected = (d.additive && selected) || d.includes(r, frame)
		}
		if selected {
			handles = append(handles, editorHandle(r))
		}
		node := visibleNode{n, r, selected}
		if frame {
			if d != nil && d.drop == n.ID {
				drop = r
			}
			frames = append(frames, node)
		} else {
			cards = append(cards, node)
		}
	}
	// Keep a world-anchored grid at a useful spacing across zoom levels.
	step := 24 * e.zoom
	for step < 18 {
		step *= 2
	}
	for step > 36 {
		step /= 2
	}
	start := func(center, world float64) float32 {
		offset := math.Mod(center/2-world*e.zoom, step)
		return float32(math.Mod(offset+step, step))
	}
	x0, y0 := start(e.width, e.x), start(e.height, e.y)
	stage.Draw(func(pt *ui.Painter, box ui.Rect) {
		for x := x0; x < box.W; x += float32(step) {
			for y := y0; y < box.H; y += float32(step) {
				pt.Fill(ui.Rect{X: box.X + x, Y: box.Y + y, W: 1.5, H: 1.5}, p.Foreground.Alpha(.14), .75)
			}
		}
	})
	stage.Children(func() {
		for layer, visible := range [][]visibleNode{frames, cards} {
			if layer == 1 && len(canvas.Edges) > 0 {
				ui.Box(c.Key("edge-layer")).Absolute().Left(0).Top(0).Right(0).Bottom(0).IgnoreInput(true).Draw(func(pt *ui.Painter, box ui.Rect) {
					for _, edge := range canvas.Edges {
						from, to := endpoints[edge.From], endpoints[edge.To]
						if from.W > 0 && to.W > 0 {
							editorEdge(pt, p, box, from, to, edge.Kind)
						}
					}
				})
			}
			for _, card := range visible {
				n, r := card.n, card.r
				var preview ui.ImageSource
				if n.Kind == "image" && r.W >= 48 && r.H >= 64 && e.preview != nil {
					preview = e.preview(n.Path)
				}
				editing := e.tab != nil && e.tab.inline != nil && e.tab.inline.node.ID == n.ID
				if editing && n.Kind == "text" {
					continue
				}
				editorCard(c, p, *n, r, card.selected, hover == n.ID, preview, editing)
			}
		}
		if e.tab != nil {
			e.tab.renderInline(c)
		}
	})
	stage.DrawOver(func(pt *ui.Painter, box ui.Rect) {
		if drop.W > 0 {
			r := drop
			r.X, r.Y = box.X+r.X, box.Y+r.Y
			radius := min(p.RadiusLg, r.W/2, r.H/2)
			pt.Fill(r, p.SelectionAccent().Alpha(.08), radius)
			pt.Stroke(r, p.SelectionAccent(), 3, radius)
		}
		if marquee {
			r := d.box
			r.X, r.Y = box.X+r.X, box.Y+r.Y
			pt.Fill(r, p.SelectionAccent().Alpha(.1), 0)
			pt.Stroke(r, p.SelectionAccent(), 1, 0)
		}
		for _, r := range handles {
			handle := ui.Rect{X: box.X + r.X + 4, Y: box.Y + r.Y + 4, W: 8, H: 8}
			pt.Fill(handle, p.Surface, 2)
			pt.Stroke(handle, p.SelectionAccent(), 2, 2)
		}
	})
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

func editorCard(c *ui.Context, p *theme.Palette, n model.Node, r ui.Rect, selected, hover bool, preview ui.ImageSource, editing bool) {
	// Borders affect layout. Tint the fill instead, even on dark themes where
	// SelectionAccent can equal the card surface.
	var tint float32
	if selected {
		tint = .11
	} else if hover {
		tint = .045
	}
	fill, border := p.Surface, p.Border
	if n.Kind == "frame" {
		fill, border = p.Foreground.Alpha(.035+tint), p.Foreground.Alpha(.23)
	} else if tint > 0 {
		fill = fill.Mix(p.Foreground, tint)
	}
	card := ui.Column(c.Key("node:"+n.ID)).IgnoreInput(true).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).
		Radius(min(p.RadiusLg, r.W/2, r.H/2)).Background(fill).Border(1, border).Clip().Label(n.Name).AccessSelected(selected)
	if n.Kind == "text" && n.Text != "" && n.Name == annotationName(n.Text) {
		if r.W > 20 && r.H > 16 {
			card.Padding(9, 13).Children(func() {
				ui.Text(c, boundedBody(n.Text, 6144)).FontSize(kit.RowFont).LineHeight(1.4).TextColor(p.Foreground).MaxLines(max(1, min(64, int((r.H-14)/20)))).Ellipsis("…").FillWidth()
			})
		}
		return
	}
	if r.W < 24 || r.H < 24 {
		return
	}
	card.Padding(8, 10).Gap(6).Children(func() {
		ui.Row(c).FillWidth().Height(20).AlignItems(ui.Center).Gap(7).Children(func() {
			if editing {
				return
			}
			ui.Icon(c, editorGlyph(n.Kind)).FontSize(16).TextColor(p.SecondaryInk())
			if r.W >= 62 {
				ui.Text(c, n.Name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(kit.RowFont).TextColor(p.SurfaceForeground)
			}
		})
		if preview != nil {
			ui.Image(c, preview).FillWidth().Grow(1).MinHeight(0).Height(0).Fit(ui.Contain).Label(n.Name)
			return
		}
		lines := min(12, int((r.H-42)/20))
		if lines <= 0 || r.W <= 48 {
			return
		}
		body := n.Path
		if body == "" {
			body = n.Text
		}
		// MaxLines limits paint, not shaping. Bound source size as well.
		body = boundedBody(body, lines*512)
		if body = strings.TrimSpace(body); body != "" {
			ui.Text(c, body).FillWidth().FontSize(kit.RowFont).LineHeight(1.4).MaxLines(lines).Ellipsis("…").TextColor(p.SecondaryInk())
		}
	})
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
