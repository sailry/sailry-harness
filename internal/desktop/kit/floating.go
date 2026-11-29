package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Floating paints a floating panel (menus, selects, popovers, dialogs,
// toasts, tooltips and hover cards) in the one look they share: frost, a
// backdrop blur of FloatingBlur DIP (it samples the elements painted under
// the panel in the same frame: overlays paint above the content in one
// scene) over the opaque popover color, toned by that color again at
// FloatingTint (FloatingTintLight at least in light mode), at the large radius, in the popover's text color, with a
// 1 DIP edge a step off that surface. No background or shadow. It is the
// one place their surface is set.
func Floating(c *ui.Context, el ui.Element) ui.Element {
	return FloatingWithTint(c, el, FloatingTint)
}

// FloatingWithTint sets how strongly the panel color covers its blurred backdrop.
func FloatingWithTint(c *ui.Context, el ui.Element, tint float32) ui.Element {
	p := theme.Of(c)
	surface := p.Floating().Over(Opaque(p.Background))
	if p.Dark {
		surface = surface.Mix(Opaque(p.Foreground), FloatingLift)
	} else {
		tint = max(tint, FloatingTintLight)
	}
	m := frost{blur: FloatingBlur, base: surface, tint: surface.Alpha(tint)}
	return m.on(c, el.Radius(p.RadiusLg)).TextColor(p.PopoverForeground).Border(1, floatingEdge(p))
}

// floatingEdge is a step off the frost: lighter in dark mode, darker in
// light. It is translucent, so it follows what shows through.
func floatingEdge(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.RGBA(255, 255, 255, 0.04)
	}
	return ui.RGBA(0, 0, 0, 0.06)
}

const (
	// FloatingBlur is the frost's blur radius in DIP.
	FloatingBlur = 18
	// FloatingTint is how strongly the popover color covers the blurred
	// backdrop, from 0 (the backdrop alone) to 1 (opaque). Dark panels let
	// the page show through a little while their text stays clear of it.
	FloatingTint = 0.6
	// DialogTint is dialogs' tint. A dialog covers much of a busy page, and
	// at FloatingTint the page's lanes and text read through it, while a
	// small menu over a calm control looks nearly opaque at the same tint;
	// the higher tint makes both read alike.
	DialogTint = 0.8
	// FloatingTintLight is light mode's least tint: a light panel over a
	// busy or dimmed page reads gray and see-through at FloatingTint.
	FloatingTintLight = 0.9
	// FloatingLift is how far dark mode's surface moves from the popover
	// color toward the foreground, so the panels read lighter than the page.
	FloatingLift = 0.1
)
