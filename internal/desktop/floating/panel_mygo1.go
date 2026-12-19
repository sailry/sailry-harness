//go:build mygo1

// Package floating shares panel materials between the host and desktop controls.
package floating

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const (
	FloatingBlur      = 18
	FloatingTint      = 0.9
	DialogTint        = 0.9
	FloatingTintLight = 0.9
	FloatingLift      = 0.02
	DialogDarkDepth   = 0.20
)

// Panel gives a popup its shared material, text color, rim and shadow.
func Panel(c *ui.Context, el ui.Element) ui.Element {
	return PanelWithTint(c, el, FloatingTint)
}

// PanelWithTint sets how strongly the panel covers its blurred backdrop.
func PanelWithTint(c *ui.Context, el ui.Element, tint float32) ui.Element {
	return surface(c, el, tint, false)
}

// Dialog gives a modal panel a deeper shadow than a regular popover.
func Dialog(c *ui.Context, el ui.Element) ui.Element {
	return surface(c, el, DialogTint, true)
}

func surface(c *ui.Context, el ui.Element, tint float32, dialog bool) ui.Element {
	return el.Style(style.Dynamic(func() style.Attr {
		p, prefs := theme.Of(c), c.Preferences()
		attrs := []style.Attr{style.Radius(p.RadiusLg), style.TextColor(p.PopoverForeground)}
		if prefs.ReduceTransparency || prefs.HighContrast {
			attrs = append(attrs, style.Background(material(p, tint, dialog).base))
		}
		edge := p.Foreground.Alpha(.10)
		if p.Dark {
			edge = p.Foreground.Alpha(.11)
		}
		if prefs.HighContrast {
			edge = edge.Mix(p.PopoverForeground, .45)
		}
		var shadows []style.BoxShadow
		switch {
		case p.Variant != nil:
			attrs = append(attrs, style.BorderWidth(1), style.BorderColor(edge))
		case p.Dark && !prefs.HighContrast:
			shadows = darkRim(p)
		default:
			// An inset rim separates white popovers from a white page without
			// moving content when the appearance or contrast changes.
			shadows = append(shadows, style.BoxShadow{Inset: true, Spread: 1, Color: edge})
		}
		switch {
		case p.Dark:
			shadows = darkShadow(p, shadows, dialog)
		case p.Variant == nil:
			shadows = append(shadows, style.BoxShadow{Y: 4, Blur: 14, Spread: -3, Color: opaque(p.Backdrop()).Alpha(.10)})
		case dialog:
			shadows = append(shadows, style.BoxShadow{Y: 12, Blur: 32, Color: style.RGBA(0, 0, 0, .14)})
		default:
			shadows = append(shadows, style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, .10)})
		}
		return style.Of(append(attrs, style.Shadow(shadows))...)
	})).MaterialFunc(func() ui.Material {
		if prefs := c.Preferences(); prefs.ReduceTransparency || prefs.HighContrast {
			return nil
		}
		return material(theme.Of(c), tint, dialog)
	})
}

func material(p *theme.Palette, tint float32, dialog bool) frost {
	bg := opaque(p.Background)
	base := p.Floating().Over(bg)
	switch {
	case !p.Dark:
		tint = max(tint, FloatingTintLight)
	case p.Variant == nil:
		base = RaisedFill(p, tint)
	case dialog:
		base = base.Mix(bg, DialogDarkDepth)
	default:
		base = base.Mix(opaque(p.Foreground), FloatingLift)
	}
	return frost{base: base, tint: base.Alpha(tint)}
}

func opaque(c style.Color) style.Color {
	c.A = 255
	return c
}

// RaisedFill keeps the composer and floating panels at the same contrast
// against a dark pane, even though their tints differ.
func RaisedFill(p *theme.Palette, tint float32) style.Color {
	return p.Tokens.FillTertiary.Alpha(.4 / max(.4, tint)).Over(opaque(p.Background))
}

func darkRim(p *theme.Palette) []style.BoxShadow {
	light := p.Tokens.TextBase
	return []style.BoxShadow{
		{Inset: true, Spread: .5, Color: light.Alpha(.048)},
		{Inset: true, Y: .5, Color: light.Alpha(.07)},
	}
}

func darkShadow(p *theme.Palette, shadows []style.BoxShadow, dialog bool) []style.BoxShadow {
	ink := opaque(p.Backdrop())
	shadows = append(shadows, style.BoxShadow{Y: 1, Blur: 4, Spread: -1, Color: ink.Alpha(.10)})
	if dialog {
		return append(shadows, style.BoxShadow{Y: 10, Blur: 28, Spread: -5, Color: ink.Alpha(.24)})
	}
	return append(shadows, style.BoxShadow{Y: 5, Blur: 16, Spread: -3, Color: ink.Alpha(.16)})
}
