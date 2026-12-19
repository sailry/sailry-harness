//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SubtleProps is what a Subtle trigger shows. Only Text is required.
type SubtleProps struct {
	// Text is the visible label.
	Text string
	// Name is the accessible name, Text when empty: a menu trigger can be
	// named for what it chooses while it shows the current choice.
	Name string
	// Icon leads the label; nil shows none.
	Icon *ui.SVG
	// Color is the label's and icon's color, the foreground when zero.
	Color ui.Color
	// Selected keeps the pressed background, for a toggle that is on.
	Selected bool
	// Arrow ends the trigger with a menu's chevron in the muted color.
	Arrow bool
	// MaxWidth caps the trigger, which then shrinks and truncates its label;
	// zero leaves it at its natural width.
	MaxWidth float32
}

// Subtle is crate::theme::subtle_button on a round trigger: a ghost
// button of Kit's default size, 32 high, 10 at each end, a 16 icon 8 before
// its 14 label. It gives a button without a look (a MenuButton's trigger,
// a ButtonBase) the look, as GhostLook.
func Subtle(c *ui.Context, b ui.Element, props SubtleProps) ui.Element {
	p := theme.Of(c)
	name := props.Name
	if name == "" {
		name = props.Text
	}
	color := props.Color
	if color.A == 0 {
		color = p.Foreground
	}
	truncate := props.MaxWidth > 0
	GhostLook(c, b, props.Selected).Label(name).Height(32).PaddingX(10).Gap(8).Radius(16).TextColor(color)
	if truncate {
		b.MaxWidth(props.MaxWidth).MinWidth(0).Shrink(1)
	}
	return b.Children(func() {
		if props.Icon != nil {
			icon := ui.Icon(c, props.Icon).FontSize(16)
			if truncate {
				icon.Shrink(0)
			}
		}
		text := ui.Text(c, props.Text).FontSize(RowFont).SingleLine()
		if truncate {
			text.MinWidth(0).Shrink(1)
		}
		if props.Arrow {
			ui.Icon(c, icons.ChevronDown).FontSize(14).Shrink(0).TextColor(p.MutedForeground)
		}
	})
}
