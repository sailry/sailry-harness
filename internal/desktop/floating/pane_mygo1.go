//go:build mygo1

package floating

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PaneRim keeps the same inset in both modes. The light pane's shadow falls
// entirely in the gutter.
func PaneRim(p *theme.Palette, el ui.Element) ui.Element {
	if p.Variant != nil {
		return el.Style(style.BorderWidth(1), style.BorderColor(p.WorkspaceBorder()))
	}
	el.Style(style.Padding(1))
	if p.Dark {
		return el.Style(style.Shadow(darkRim(p)))
	}
	return el.Style(style.Shadow(lightShadow(p)))
}

func workspaceRadius(p *theme.Palette) float32 { return p.RadiusLg + p.Radius/2 }

// WorkspaceInnerRadius follows the inside edge of the one-DIP workspace rim.
func WorkspaceInnerRadius(p *theme.Palette) float32 { return max(0, workspaceRadius(p)-1) }

// WorkspaceRim is for a large workspace pane with a fixed corner radius.
func WorkspaceRim(p *theme.Palette, el ui.Element) ui.Element {
	radius := workspaceRadius(p)
	el.Style(style.Radius(radius), style.Overflow(style.Clip))
	if p.Variant != nil || p.Dark {
		return PaneRim(p, el)
	}
	// With only a vertical offset, the shadow can only fall below the
	// bottom edge and rounded corners. Limit rasterization to this strip.
	shadow := lightShadow(p)
	return el.Style(style.Padding(1)).DrawOver(func(pt *ui.Painter, box ui.Rect) {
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
	if !p.Dark {
		return el.Style(style.Shadow(lightShadow(p), style.BoxShadow{Y: 1, Blur: 1.5, Spread: -.5, Color: p.Backdrop().Alpha(.065)}))
	}
	return el.Style(style.Shadow(darkShadow(p, darkRim(p), false)))
}
