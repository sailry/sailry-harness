//go:build mygo1

package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/floating"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const (
	FloatingBlur      = floating.FloatingBlur
	FloatingTint      = floating.FloatingTint
	DialogTint        = floating.DialogTint
	FloatingTintLight = floating.FloatingTintLight
	FloatingLift      = floating.FloatingLift
	DialogDarkDepth   = floating.DialogDarkDepth
)

// Floating paints the shared material, rim and shadow for popups.
func Floating(c *ui.Context, el ui.Element) ui.Element {
	return floating.Panel(c, el)
}

// FloatingWithTint sets how strongly the panel covers its blurred backdrop.
func FloatingWithTint(c *ui.Context, el ui.Element, tint float32) ui.Element {
	return floating.PanelWithTint(c, el, tint)
}

// FloatingDialog gives modal panels a deeper shadow than small popovers.
func FloatingDialog(c *ui.Context, el ui.Element) ui.Element {
	return floating.Dialog(c, el)
}

// RaisedFill keeps the composer and floating panels at the same contrast.
func RaisedFill(p *theme.Palette, tint float32) style.Color {
	return floating.RaisedFill(p, tint)
}

// PaneRim keeps the same inset in both modes.
func PaneRim(p *theme.Palette, el ui.Element) ui.Element {
	return floating.PaneRim(p, el)
}

// WorkspaceInnerRadius follows the inside edge of the one-DIP workspace rim.
func WorkspaceInnerRadius(p *theme.Palette) float32 {
	return floating.WorkspaceInnerRadius(p)
}

// WorkspaceRim is for a large workspace pane with a fixed corner radius.
func WorkspaceRim(p *theme.Palette, el ui.Element) ui.Element {
	return floating.WorkspaceRim(p, el)
}

// Raised gives floating surfaces and the composer an extra degree of depth.
func Raised(p *theme.Palette, el ui.Element) ui.Element {
	return floating.Raised(p, el)
}
