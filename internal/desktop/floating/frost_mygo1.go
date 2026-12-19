//go:build mygo1

package floating

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Composite the blurred backdrop over an opaque base before tinting it, so
// sharp pixels cannot show through translucent windows. Dither by half an
// 8-bit step to avoid banding on dark backdrops.
var frostShader = shader.MustCompile(`package main

var Base vec4
var Tint vec4

func Fragment(dst vec4, pos vec2) vec4 {
	c := backdropSample(pos)
	c = c + Base*(1-c.a)
	c = Tint + c*(1-Tint.a)
	n := fract(sin(dot(pos, vec2(12.9898, 78.233))) * 43758.5453)
	c.rgb = c.rgb + (n-0.5)/255
	return c
}
`)

type frost struct {
	base, tint style.Color
}

func (f frost) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	draw := func(r ui.Rect) {
		frostShader.Draw(p, r, shader.Options{Radius: radii[0], BackdropBlur: FloatingBlur,
			Uniforms: map[string]any{"Base": premul(f.base), "Tint": premul(f.tint)}})
	}
	// The shader rounds all four corners. Hide the lower arc on flat-bottom trays.
	if radii[0] > 0 && radii[2] == 0 && radii[3] == 0 {
		p.Clip(box, 0, func() { draw(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: box.H + radii[0]}) })
		return
	}
	draw(box)
}

func premul(c style.Color) [4]float32 {
	a := float32(c.A) / 255
	return [4]float32{float32(c.R) / 255 * a, float32(c.G) / 255 * a, float32(c.B) / 255 * a, a}
}
