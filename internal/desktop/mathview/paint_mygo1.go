//go:build mygo1

package mathview

import (
	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func ink(t *ui.Theme, paint untie.Paint) style.Color {
	if paint.HasExplicit {
		c := paint.Explicit
		return style.RGBA(c.R, c.G, c.B, float32(c.A)/255)
	}
	switch paint.Role {
	case untie.RolePlaceholder:
		return t.TextMuted
	case untie.RoleError:
		return t.Danger
	}
	return t.Text
}

func paint(p *ui.Painter, clip ui.Rect, box *untie.Box, tr render.Transform) {
	if p == nil || clip.W <= 0 || clip.H <= 0 {
		return
	}
	p.Clip(clip, 0, func() {
		var outline ui.Path
		_ = render.Walk(box, func(cmd render.Command) error {
			color := ink(p.Theme(), cmd.Paint)
			if cmd.Kind == render.CommandRule {
				b := tr.ApplyRect(cmd.Rect)
				p.Fill(ui.Rect{X: b.X, Y: b.Y, W: b.Width, H: b.Height}, color, 0)
				return nil
			}
			// Compose the glyph's em placement with the view transform
			// once per glyph, without materializing an intermediate path.
			glyph := render.Transform{Scale: tr.Scale * cmd.Em, Offset: tr.Apply(cmd.At)}
			outline.Reset()
			for _, s := range cmd.Path.Segments {
				a := glyph.Apply(s.Points[0])
				switch s.Op {
				case untie.SegClose:
					outline.Close()
				case untie.SegMoveTo:
					outline.MoveTo(a.X, a.Y)
				case untie.SegLineTo:
					outline.LineTo(a.X, a.Y)
				case untie.SegQuadTo:
					b := glyph.Apply(s.Points[1])
					outline.QuadTo(a.X, a.Y, b.X, b.Y)
				case untie.SegCubeTo:
					b, c := glyph.Apply(s.Points[1]), glyph.Apply(s.Points[2])
					outline.CubeTo(a.X, a.Y, b.X, b.Y, c.X, c.Y)
				}
			}
			p.FillPath(&outline, color)
			return nil
		})
	})
}
