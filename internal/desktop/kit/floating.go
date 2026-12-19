//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Floating paints the shared material, rim and shadow for menus, selects,
// popovers, toasts, tooltips and hover cards.
func Floating(c *ui.Context, el ui.Element) ui.Element {
	return FloatingWithTint(c, el, FloatingTint)
}

// FloatingWithTint sets how strongly the panel color covers its blurred backdrop.
func FloatingWithTint(c *ui.Context, el ui.Element, tint float32) ui.Element {
	return floatingSurface(c, el, tint, false)
}

// FloatingDialog gives modal panels a deeper shadow than small popovers.
func FloatingDialog(c *ui.Context, el ui.Element) ui.Element {
	return floatingSurface(c, el, DialogTint, true)
}

func floatingSurface(c *ui.Context, el ui.Element, tint float32, dialog bool) ui.Element {
	p := theme.Of(c)
	bg := Opaque(p.Background)
	surface := p.Floating().Over(bg)
	if p.Dark {
		if p.Variant == nil {
			surface = RaisedFill(p, tint)
		} else if dialog {
			surface = surface.Mix(bg, DialogDarkDepth)
		} else {
			surface = surface.Mix(Opaque(p.Foreground), FloatingLift)
		}
	} else {
		tint = max(tint, FloatingTintLight)
	}
	m := frost{blur: FloatingBlur, base: surface, tint: surface.Alpha(tint)}
	el = m.on(c, el.Radius(p.RadiusLg)).TextColor(p.PopoverForeground)
	if p.Variant != nil {
		el.Border(1, floatingEdge(p))
	} else if p.Dark {
		darkRim(p, el)
	}
	if p.Dark {
		return darkShadow(p, el, dialog)
	}
	if p.Variant == nil {
		// An inset rim separates white popovers from a white document
		// without consuming padding or shifting content on a theme change.
		return el.InsetShadow(0, 0, 0, 1, floatingEdge(p)).
			Shadow(0, 4, 14, -3, Opaque(p.Backdrop()).Alpha(.10))
	}
	if dialog {
		el.Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.14))
	} else {
		el.Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.10))
	}
	return el
}

// RaisedFill keeps the same contrast against a dark pane for the composer
// and floating panels, even though their frost tints differ.
func RaisedFill(p *theme.Palette, tint float32) ui.Color {
	return p.Tokens.FillTertiary.Alpha(.4 / max(.4, tint)).Over(Opaque(p.Background))
}

// Window panes, the composer and popovers share a fine inner rim. Both
// highlights land in the same half DIP along the top, including the arc.
func darkRim(p *theme.Palette, el ui.Element) ui.Element {
	light := p.Tokens.TextBase
	return el.InsetShadow(0, 0, 0, .5, light.Alpha(.048)).
		InsetShadow(0, .5, 0, 0, light.Alpha(.07))
}

// PaneRim holds the same inset in both modes. The light pane ends at
// its fill. Its shadow falls entirely in the gutter.
func PaneRim(p *theme.Palette, el ui.Element) ui.Element {
	if p.Variant != nil {
		return el.Border(1, p.WorkspaceBorder())
	}
	el.Padding(1)
	if p.Dark {
		return darkRim(p, el)
	}
	return lightShadow(p, el)
}

func workspaceRadius(p *theme.Palette) float32 { return p.RadiusLg + p.Radius/2 }

// WorkspaceInnerRadius follows the inside edge of the one-DIP workspace rim.
func WorkspaceInnerRadius(p *theme.Palette) float32 { return max(0, workspaceRadius(p)-1) }

// WorkspaceRim is for a large workspace pane with a fixed corner radius.
// Keep ordinary PaneRim for other radii and for custom and dark themes.
func WorkspaceRim(p *theme.Palette, el ui.Element) ui.Element {
	radius := workspaceRadius(p)
	el.Radius(radius).Clip()
	if p.Variant != nil || p.Dark {
		return PaneRim(p, el)
	}
	el.Padding(1)
	// This contact shadow has no blur or horizontal offset. Only the
	// bottom edge and rounded corners can cast it. Limit rasterization to
	// this strip rather than evaluating coverage over the entire pane on
	// each scroll. Keep the original box for pixel snapping and curvature.
	ink := Opaque(p.Backdrop()).Alpha(.025)
	return el.DrawOver(func(pt *ui.Painter, box ui.Rect) {
		depth := min(box.H, radius*2+2)
		strip := ui.Rect{X: box.X, Y: box.Y + box.H - depth, W: box.W, H: depth + 2}
		pt.Clip(strip, 0, func() { pt.Shadow(box, radius, 0, .51, 0, 0, ink) })
	})
}

// Let the two fills meet directly at the top and sides. A tiny vertical
// offset puts the contact shadow below the surface, without an outline.
func lightShadow(p *theme.Palette, el ui.Element) ui.Element {
	return el.Shadow(0, .51, 0, 0, Opaque(p.Backdrop()).Alpha(.025))
}

// Raised gives floating surfaces and the composer an extra degree of depth.
func Raised(p *theme.Palette, el ui.Element) ui.Element {
	if !p.Dark {
		return lightShadow(p, el).Shadow(0, 1, 1.5, -.5, p.Backdrop().Alpha(.065))
	}
	return darkShadow(p, darkRim(p, el), false)
}

// Keep the contact shadow close to the rim. Dialogs use a wider falloff
// in place of the regular shadow so their shadows never accumulate.
func darkShadow(p *theme.Palette, el ui.Element, dialog bool) ui.Element {
	ink := Opaque(p.Backdrop())
	el.Shadow(0, 1, 4, -1, ink.Alpha(.10))
	if dialog {
		return el.Shadow(0, 10, 28, -5, ink.Alpha(.24))
	}
	return el.Shadow(0, 5, 16, -3, ink.Alpha(.16))
}

// floatingEdge is a step off the frost: lighter in dark mode, darker in
// light. It is translucent, so it follows what shows through.
func floatingEdge(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Foreground.Alpha(0.11)
	}
	return p.Foreground.Alpha(0.10)
}

const (
	// FloatingBlur is the frost's blur radius in DIP.
	FloatingBlur = 18
	// FloatingTint is how strongly floating panels (menus, selects, popovers,
	// tooltips, hover cards, toasts, and dialogs) cover the blurred backdrop in
	// dark mode, from 0 (the backdrop alone) to 1 (opaque).
	FloatingTint = 0.9
	// DialogTint is dialogs' dark-mode tint, unified with FloatingTint at 90%.
	DialogTint = 0.9
	// FloatingTintLight is light mode's least tint: a light panel over a
	// busy or dimmed page reads gray and see-through at FloatingTint.
	FloatingTintLight = 0.9
	// FloatingLift is how far dark mode's surface moves from the popover
	// color toward the foreground, so the panels read lighter than the page.
	FloatingLift = 0.02
	// DialogDarkDepth deepens dark-mode modal surfaces toward the page
	// background so high-opacity dialogs stay rich rather than washed-out gray.
	DialogDarkDepth = 0.20
)
