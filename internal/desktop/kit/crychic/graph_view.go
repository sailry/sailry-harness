package crychic

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// GraphCommit is the desktop's presentation of a commit, newest first.
// Parents are full IDs; Refs are already fitted to the available width.
type GraphCommit struct {
	Hash, Message, Author string
	Lane                  int
	Parents, Refs         []string
}

func drawCommitGraph(c *ui.Context, label string, commits []GraphCommit, rows map[string]int) ui.Element {
	lanes := 0
	for _, k := range commits {
		lanes = max(lanes, k.Lane+1)
	}
	// Keep rows and painted lanes on one geometry, including when a retained
	// graph changes density without a new history page.
	spacing := ui.NewMemo(func() float32 { return c.Theme().Space(1) })
	list := ui.Column().Direction(ui.LeftToRight).Role(ui.RoleList).Label(label).IgnoreInput(true).
		Style(s.Width(s.Fill), s.NoShrink(true), s.PaddingY(spacing.Get), s.Overflow(s.Clip))
	var paint func(*ui.Painter, ui.Rect)
	ui.Watch(spacing.Get, func(unit, _ float32) {
		paint = graphPainter(commits, rows, 3*unit, 4*unit, unit, 9*unit)
		list.Repaint()
	})
	list.Draw(func(p *ui.Painter, r ui.Rect) { paint(p, r) })
	height := func() float32 { return 9 * spacing.Get() }
	pad := func() float32 { return 3 * spacing.Get() }
	gutter := func() float32 { return pad() + float32(lanes)*4*spacing.Get() }
	list.Children(func() {
		for i, k := range commits {
			ui.Row().Role(ui.RoleListItem).Label(k.Message).PositionInSet(i+1, len(commits)).
				Style(s.Width(s.Fill), s.Height(height), s.NoShrink(true), s.Align(s.Center),
					s.PaddingLeft(gutter), s.PaddingRight(pad), s.Gap(6), s.FontSize(14)).Children(func() {
				ui.Text(k.Hash[:min(len(k.Hash), 7)]).Style(s.Font("monospace"), s.FontSize(12),
					s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				for _, ref := range k.Refs {
					ui.Text(ref).Style(s.FontSize(12), s.SingleLine(true), s.PaddingX(4), s.PaddingY(2),
						s.Background(s.Palette.Surface), s.Radius(4))
				}
				ui.Text(k.Message).Style(s.Grow(1), s.SingleLine(true))
				if k.Author != "" {
					ui.Text(k.Author).Style(s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
				}
			})
		}
	})
	return list
}

// Resolve parent IDs once at mount. Painting should not read the caller's
// mutable history cache, even if a new page arrives between frames.
func graphPainter(commits []GraphCommit, rows map[string]int, pad, pitch, top, height float32) func(*ui.Painter, ui.Rect) {
	type dot struct {
		x, y float32
		lane int
	}
	type edge struct {
		from, to dot
		bend     float32
	}
	dots := make([]dot, len(commits))
	edges := make([]edge, 0, len(commits))
	var next [graphLanes]int
	for i := len(commits) - 1; i >= 0; i-- {
		k := commits[i]
		child := dot{pad + (float32(k.Lane)+0.5)*pitch, top + (float32(i)+0.5)*height, k.Lane}
		dots[i] = child
		for _, id := range k.Parents {
			j, listed := rows[id]
			if !listed {
				// Continue off-page parents down the child's reserved lane.
				end := dot{child.x, top + float32(len(commits))*height, child.lane}
				edges = append(edges, edge{child, end, 0})
				continue
			}
			parent := dots[j]
			bend := child.y
			if next[parent.lane] != j {
				// Do not cross an intervening dot in the destination lane.
				bend = parent.y - height
			}
			edges = append(edges, edge{child, parent, bend})
		}
		next[k.Lane] = i
	}
	return func(p *ui.Painter, r ui.Rect) {
		t := p.Theme()
		ink := [graphLanes]s.Color{t.Accent, t.Success, t.Warning, t.Danger,
			t.Accent.Mix(t.Success, 0.5), t.Warning.Mix(t.Danger, 0.5),
			t.Accent.Mix(t.Danger, 0.5), t.TextMuted}
		for _, e := range edges {
			x, y := r.X+e.from.x, r.Y+e.from.y
			u, v := r.X+e.to.x, r.Y+e.to.y
			color := ink[e.to.lane]
			if x == u {
				p.Line(x, y, u, v, 2, color)
				continue
			}
			start := r.Y + e.bend
			mid := start + height/2
			var path ui.Path
			path.MoveTo(x, y).LineTo(x, start).CubeTo(x, mid, u, mid, u, start+height).LineTo(u, v)
			p.StrokePath(&path, 2, color)
		}
		for _, d := range dots {
			x, y := r.X+d.x, r.Y+d.y
			p.Fill(ui.Rect{X: x - 6, Y: y - 6, W: 12, H: 12}, t.Background, 6)
			p.Fill(ui.Rect{X: x - 4, Y: y - 4, W: 8, H: 8}, ink[d.lane], 4)
		}
	}
}
