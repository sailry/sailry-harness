//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SubtleProps is what a Subtle trigger shows. Only Text is required.
type SubtleProps struct {
	Text string
	// Name is the accessible name, Text when empty.
	Name string
	Icon *ui.SVG
	// Color defaults to the foreground.
	Color s.Color
	// Selected keeps the pressed background, for a toggle that is on.
	Selected bool
	// Arrow ends the trigger with a menu's chevron in the muted color.
	Arrow bool
	// MaxWidth caps the trigger, which then shrinks and truncates its label;
	// zero leaves it at its natural width.
	MaxWidth float32
}

// Subtle gives a ButtonBase or menu trigger a rounded ghost button look.
func Subtle(c *ui.Context, b ui.Element, props SubtleProps) ui.Element {
	name := props.Name
	if name == "" {
		name = props.Text
	}
	truncate := props.MaxWidth > 0
	GhostLook(c, b, props.Selected).Label(name).Style(s.Height(32), s.PaddingX(10), s.Gap(8), s.Radius(16))
	if props.Color.A != 0 {
		b.Style(s.TextColor(props.Color))
	}
	if truncate {
		b.Style(s.MaxWidth(props.MaxWidth), s.MinWidth(0), s.Shrink(1))
	}
	return b.Children(func() {
		if props.Icon != nil {
			icon := ui.Icon(props.Icon).Style(s.FontSize(16))
			if truncate {
				icon.Style(s.Shrink(0))
			}
		}
		text := ui.Text(props.Text).Style(s.FontSize(RowFont), s.SingleLine(true))
		if truncate {
			text.Style(s.MinWidth(0), s.Shrink(1))
		}
		if props.Arrow {
			ui.Icon(icons.ChevronDown).Style(s.FontSize(14), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
		}
	})
}
