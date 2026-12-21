package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"github.com/sailry/sailry-harness/internal/desktop/floating"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// frostShader is a backdrop blur that ends opaque: the blurred backdrop
// over Base, then Tint over that, then a dither of half an 8-bit step.
// glass.Blur returns the backdrop's own alpha, so over our translucent
// (vibrant) window the sharp pixels under the panel show through what it
// draws; compositing over an opaque Base covers them. The dither breaks
// the bands a wide blur of a dark backdrop leaves in 8 bits.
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

// frost is the floating panels' material: a backdrop blur of blur DIP
// over the opaque base, toned by tint.
type frost struct {
	blur       float32
	base, tint style.Color
}

// PaintMaterial paints the frost over box, rounded by radii.
func (f frost) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	draw := func(r ui.Rect) {
		frostShader.Draw(p, r, shader.Options{Radius: radii[0], BackdropBlur: f.blur,
			Uniforms: map[string]any{"Base": premul(f.base), "Tint": premul(f.tint)}})
	}
	// The shader rounds every corner alike: square bottom corners (a tray
	// sitting on the composer) draw it taller and clip it to the box.
	if radii[0] > 0 && radii[2] == 0 && radii[3] == 0 {
		p.Clip(box, 0, func() { draw(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: box.H + radii[0]}) })
		return
	}
	draw(box)
}

// premul is c as premultiplied RGBA in 0..1, as the shader takes colors.
func premul(c style.Color) [4]float32 {
	a := float32(c.A) / 255
	return [4]float32{float32(c.R) / 255 * a, float32(c.G) / 255 * a, float32(c.B) / 255 * a, a}
}

// Opaque is c at full alpha. style.Color.Alpha multiplies the alpha, so
// Alpha(1) keeps a translucent color translucent.
func Opaque(c style.Color) style.Color {
	c.A = 255
	return c
}

// CardSurface frames grouped rows and resource cards. Keep the one DIP
// border in layout, including when the ring is only visible on selection.
func CardSurface(c *ui.Context, el ui.Element) ui.Element {
	return el.Style(style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		if !p.Dark && p.Variant == nil {
			return style.Of(style.BorderColor(style.Transparent), style.Background(p.Surface.Over(p.Background)), style.Shadow(style.BoxShadow{Y: .51, Color: Opaque(p.Backdrop()).Alpha(.025)}))
		}
		if c.Preferences().ReduceTransparency {
			return style.Background(p.Surface.Over(Opaque(p.Background)))
		}
		return style.Attr{}
	})).MaterialFunc(func() ui.Material {
		p := theme.Of(c)
		if !p.Dark && p.Variant == nil || c.Preferences().ReduceTransparency {
			return nil
		}
		return frostLayer(p, p.Surface, CardTint)
	})
}

// Frost gives el a backdrop blur of SurfaceBlur toned by base instead
// of a flat background: the composer's surface and its queue tray and
// the surface cards (settings cards, resource and market cards, lists),
// so what is under them, and a theme's backdrop, shows through blurred.
// A translucent base (a theme's muted fill) is taken as it shows over the
// window background, so the theme sets only the color.
// tint is how strongly the color covers the blurred backdrop (SurfaceTint,
// CardTint): the app sets it, never a theme.
func Frost(c *ui.Context, el ui.Element, base style.Color, tint float32) ui.Element {
	return FrostFunc(c, el, func(*theme.Palette) style.Color { return base }, tint)
}

// FrostFunc follows the palette in both the material and its opaque fallback
// without replacing the element or its children.
func FrostFunc(c *ui.Context, el ui.Element, base func(*theme.Palette) style.Color, tint float32) ui.Element {
	return el.Style(style.Dynamic(func() style.Attr {
		if c.Preferences().ReduceTransparency {
			p := theme.Of(c)
			return style.Background(base(p).Over(Opaque(p.Background)))
		}
		return style.Attr{}
	})).MaterialFunc(func() ui.Material {
		if c.Preferences().ReduceTransparency {
			return nil
		}
		p := theme.Of(c)
		return frostLayer(p, base(p), tint)
	})
}

func frostLayer(p *theme.Palette, base style.Color, tint float32) ui.Material {
	if !p.Dark {
		// A light card over a dark control takes its blur as a gray smudge at dark tints.
		tint = max(tint, FloatingTintLight)
	}
	fill := base.Over(Opaque(p.Background))
	return frost{blur: SurfaceBlur, base: fill, tint: fill.Alpha(tint)}
}

const (
	// SurfaceTint is the composer's and its queue tray's: they keep their
	// fill's tone and the page under them only shows faintly.
	SurfaceTint = 0.6
	// SurfaceBlur is the in-page surfaces' blur radius in DIP, below
	// FloatingBlur: the blur reads two to three radii around a box and
	// cannot be held to it, so at the floating radius a light control
	// beside a card, the button over a list, hazes the card's edge.
	SurfaceBlur = 8
	// CardTint is the surface cards' (settings, resource, market and panel
	// cards, lists): the theme's backdrop shows through them clearly.
	CardTint = 0.45
)

// Veil is a translucent fill of base at SurfaceTint, without the frost's
// blur: for the transcript's bubbles, many and scrolling, where a backdrop
// blur each would cost a frame. base is taken as it shows over the window
// background, so a theme sets only the color.
func Veil(c *ui.Context, base style.Color) style.Color {
	return base.Over(Opaque(theme.Of(c).Background)).Alpha(SurfaceTint)
}

// Pane fills a window column (the sidebar, the main page, the right
// panel) with fill. Over a theme's window art (frosted) the art shows
// through blurred, at fill's alpha (the Appearance page's container
// opacity); otherwise fill is a plain background, so the window material
// of a translucent window still shows through.
// blur is the radius in DIP (Appearance's blur slider); 0 leaves the art
// sharp under the translucent fill.
func Pane(c *ui.Context, el ui.Element, fill style.Color, frosted bool, blur float32) ui.Element {
	return BindPane(c, el, func() (style.Color, bool, float32) { return fill, frosted, blur })
}

// BindPane updates the column material without replacing its editors.
func BindPane(c *ui.Context, el ui.Element, appearance func() (style.Color, bool, float32)) ui.Element {
	el.Style(style.Dynamic(func() style.Attr { return paneFill(c, appearance) }))
	return paneMaterial(c, el, appearance)
}

// WorkspaceSurface shares the window's fill and rim across remounted columns.
// Their individual widths stay independent of material and theme changes.
func WorkspaceSurface(c *ui.Context, appearance func() (style.Color, bool, float32)) func(ui.Element) ui.Element {
	fill := ui.NewMemo(func() style.Attr { return paneFill(c, appearance) })
	look := ui.NewMemo(func() style.Attr { return floating.WorkspaceStyle(theme.Of(c), fill.Get()) })
	return func(el ui.Element) ui.Element {
		return floating.BindWorkspaceRim(c, paneMaterial(c, el, appearance), look.Get)
	}
}

func paneFill(c *ui.Context, appearance func() (style.Color, bool, float32)) style.Attr {
	fill, frosted, blur := appearance()
	if !frosted || blur <= 0 || fill.A == 255 {
		return style.Background(fill)
	}
	if c.Preferences().ReduceTransparency {
		return style.Background(Opaque(fill))
	}
	return style.Attr{}
}

func paneMaterial(c *ui.Context, el ui.Element, appearance func() (style.Color, bool, float32)) ui.Element {
	return el.MaterialFunc(func() ui.Material {
		fill, frosted, blur := appearance()
		if !frosted || blur <= 0 || fill.A == 255 || c.Preferences().ReduceTransparency {
			return nil
		}
		solid := Opaque(fill).Over(Opaque(theme.Of(c).Background))
		return frost{blur: blur, base: solid, tint: solid.Alpha(float32(fill.A) / 255)}
	})
}
