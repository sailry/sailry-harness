package desktop

import (
	"math"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func (e *editor) paint(c *ui.Context, stage ui.Element, p *theme.Palette, canvas *model.Canvas, hovered func(string) bool) {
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
				ui.Box().Key("edge-layer").Style(st.Position(st.Absolute), st.Left(0), st.Top(0), st.Right(0), st.Bottom(0)).IgnoreInput(true).Draw(func(pt *ui.Painter, box ui.Rect) {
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
				editorCard(c, p, *n, r, card.selected, hovered, preview, editing)
			}
		}
	})
	stage.DrawOver(func(pt *ui.Painter, box ui.Rect) {
		if drop.W > 0 {
			r := drop
			r.X, r.Y = box.X+r.X, box.Y+r.Y
			radius := min(p.RadiusLg, r.W/2, r.H/2)
			pt.Fill(r, p.SelectionAccent().Alpha(.08), radius)
			pt.Border(r, p.SelectionAccent(), 3, radius)
		}
		if marquee {
			r := d.box
			r.X, r.Y = box.X+r.X, box.Y+r.Y
			pt.Fill(r, p.SelectionAccent().Alpha(.1), 0)
			pt.Border(r, p.SelectionAccent(), 1, 0)
		}
		for _, r := range handles {
			handle := ui.Rect{X: box.X + r.X + 4, Y: box.Y + r.Y + 4, W: 8, H: 8}
			pt.Fill(handle, p.Surface, 2)
			pt.Border(handle, p.SelectionAccent(), 2, 2)
		}
	})
}

func editorCard(c *ui.Context, p *theme.Palette, n model.Node, r ui.Rect, selected bool, hovered func(string) bool, preview ui.ImageSource, editing bool) {
	// Borders affect layout. Tint the fill instead, even on dark themes where
	// SelectionAccent can equal the card surface.
	border := p.Border
	if n.Kind == "frame" {
		border = p.Foreground.Alpha(.23)
	}
	fill := func() st.Color {
		var tint float32
		if selected {
			tint = .11
		} else if hovered(n.ID) {
			tint = .045
		}
		if n.Kind == "frame" {
			return p.Foreground.Alpha(.035 + tint)
		}
		if tint > 0 {
			return p.Surface.Mix(p.Foreground, tint)
		}
		return p.Surface
	}
	card := ui.Column().Key("node:"+n.ID).IgnoreInput(true).Style(st.Position(st.Absolute), st.Left(r.X), st.Top(r.Y), st.Width(r.W), st.Height(r.H), st.Radius(min(p.RadiusLg, r.W/2, r.H/2)), st.Background(fill), st.BorderWidth(1), st.BorderColor(border), st.Overflow(st.Clip)).Label(n.Name).AccessSelected(selected)
	if n.Kind == "text" && n.Text != "" && n.Name == annotationName(n.Text) {
		if r.W > 20 && r.H > 16 {
			card.Style(st.Padding(9, 13)).Children(func() {
				ui.Text(boundedBody(n.Text, 6144)).Style(st.FontSize(kit.RowFont), st.LineHeight(1.4), st.TextColor(p.Foreground)).Style(st.MaxLines(max(1, min(64, int((r.H-14)/20))))).Style(st.Ellipsis("…"), st.Width(st.Fill))
			})
		}
		return
	}
	if r.W < 24 || r.H < 24 {
		return
	}
	card.Style(st.Padding(8, 10), st.Gap(6)).Children(func() {
		ui.Row().Style(st.Width(st.Fill), st.Height(20), st.Align(st.Center), st.Gap(7)).Children(func() {
			if editing {
				return
			}
			ui.Icon(editorGlyph(n.Kind)).Style(st.FontSize(16), st.TextColor(p.SecondaryInk()))
			if r.W >= 62 {
				ui.Text(n.Name).Style(st.Grow(1), st.MinWidth(0), st.SingleLine(true), st.Ellipsis("…"), st.FontSize(kit.RowFont), st.TextColor(p.SurfaceForeground))
			}
		})
		if preview != nil {
			ui.Image(func() ui.ImageSource { return preview }).Fit(ui.Contain).Style(st.Width(st.Fill), st.Grow(1), st.MinHeight(0), st.Height(0)).Label(n.Name)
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
			ui.Text(body).Style(st.Width(st.Fill), st.FontSize(kit.RowFont), st.LineHeight(1.4), st.MaxLines(lines), st.Ellipsis("…"), st.TextColor(p.SecondaryInk()))
		}
	})
}
