package floating

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PaneRim keeps the same inset in both modes. The light pane's shadow falls
// entirely in the gutter.
func PaneRim(p *theme.Palette, el ui.Element) ui.Element {
	return el.Style(paneRim(p))
}

// BindPaneRim follows theme changes without remounting a focused pane.
func BindPaneRim(c *ui.Context, el ui.Element) ui.Element {
	return el.Style(style.Dynamic(func() style.Attr { return paneRim(theme.Of(c)) }))
}

var paneRim = theme.PaletteStyle(func(p *theme.Palette) style.Attr {
	if p.Variant != nil {
		return style.Of(style.BorderWidth(1), style.BorderColor(p.WorkspaceBorder()))
	}
	if p.Dark {
		return style.Of(style.Padding(1), style.Shadow(darkRim(p)))
	}
	return style.Of(style.Padding(1), style.Shadow(lightShadow(p)))
})

func workspaceRadius(p *theme.Palette) float32 { return p.RadiusLg + p.Radius/2 }

// WorkspaceInnerRadius follows the inside edge of the one-DIP workspace rim.
func WorkspaceInnerRadius(p *theme.Palette) float32 { return max(0, workspaceRadius(p)-1) }

var workspaceRim = theme.PaletteStyle(func(p *theme.Palette) style.Attr {
	base := style.Of(style.Radius(workspaceRadius(p)), style.Overflow(style.Clip))
	if p.Variant != nil {
		return style.Of(base, style.BorderWidth(1), style.BorderColor(p.WorkspaceBorder()))
	}
	if p.Dark {
		return style.Of(base, style.Padding(1), style.Shadow(darkRim(p)))
	}
	return style.Of(base, style.Padding(1))
})

// WorkspaceRim is for a large workspace pane with a fixed corner radius.
func WorkspaceRim(c *ui.Context, el ui.Element) ui.Element {
	return BindWorkspaceRim(c, el, func() style.Attr { return workspaceRim(theme.Of(c)) })
}

// WorkspaceStyle combines the rim with a window's current material fill.
func WorkspaceStyle(p *theme.Palette, fill style.Attr) style.Attr {
	return style.Of(fill, workspaceRim(p))
}

// BindWorkspaceRim applies the shared style and paints its contact shadow.
func BindWorkspaceRim(c *ui.Context, el ui.Element, look func() style.Attr) ui.Element {
	el.Style(style.Dynamic(look))
	// With only a vertical offset, the shadow can only fall below the
	// bottom edge and rounded corners. Limit rasterization to this strip.
	return el.DrawOver(func(pt *ui.Painter, box ui.Rect) {
		p := theme.Of(c)
		if p.Variant != nil || p.Dark {
			return
		}
		radius, shadow := workspaceRadius(p), lightShadow(p)
		depth := min(box.H, radius*2+2)
		strip := ui.Rect{X: box.X, Y: box.Y + box.H - depth, W: box.W, H: depth + 2}
		pt.Clip(strip, 0, func() { pt.Shadow(box, radius, 0, shadow.Y, 0, 0, shadow.Color) })
	})
}

func lightShadow(p *theme.Palette) style.BoxShadow {
	return style.BoxShadow{Y: .51, Color: opaque(p.Backdrop()).Alpha(.025)}
}

// Raised gives floating surfaces and the composer an extra degree of depth.
func Raised(p *theme.Palette, el ui.Element) ui.Element {
	return el.Style(raisedShadow(p))
}

var raisedShadow = theme.PaletteStyle(func(p *theme.Palette) style.Attr {
	if !p.Dark {
		return style.Shadow(lightShadow(p), style.BoxShadow{Y: 1, Blur: 1.5, Spread: -.5, Color: p.Backdrop().Alpha(.065)})
	}
	return style.Shadow(darkShadow(p, darkRim(p), false))
})
