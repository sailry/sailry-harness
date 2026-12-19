package kit

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ProjectColors are the colors a project's appearance names, in the
// editor's order.
var ProjectColors = []string{"none", "blue", "indigo", "violet", "magenta", "red", "orange", "amber", "green", "teal", "cyan"}

// ProjectColor is the color an appearance names: none, or no name, is the muted text,
// the others their palette at 400 in dark and 600 in light, blue for a name
// it does not know.
func ProjectColor(c *ui.Context, name string) style.Color {
	p := theme.Of(c)
	if name == "none" || name == "" {
		return p.MutedForeground
	}
	if name == "magenta" {
		name = "fuchsia"
	}
	scale := uint64(600)
	if p.Dark {
		scale = 400
	}
	if color, ok := theme.Named(name, scale); ok {
		return color
	}
	color, _ := theme.Named("blue", scale)
	return color
}

func overviewFolder(ink, shade, light style.Color) *ui.SVG {
	tint := func(amount float32) string { return svgHex(ink.Mix(light, amount)) }
	tone := func(amount float32) string { return svgHex(ink.Mix(shade, amount)) }
	return ui.MustParseSVG([]byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 56 56">
<defs>
<linearGradient id="a" x2=".3" y2="1">
<stop stop-color="%s"/>
<stop offset="1" stop-color="%s"/>
</linearGradient>
<linearGradient id="b" x2="0" y2="1">
<stop stop-color="%s"/>
<stop offset="1" stop-color="%s"/>
</linearGradient>
</defs>
<path d="M3 14Q3 9 9 9H20C25 9 24 14 30 14H46Q52 14 52 20V41Q52 47 46 47H9Q3 47 3 41Z" fill="url(#a)" stroke="%s"/>
<path d="M9 22V19Q9 17 13 17H43Q47 17 47 21V23Z" fill="%s"/>
<path d="M3 25Q3 20 9 20H48Q54 20 53 26L51 42Q50 47 45 47H11Q6 47 5 42Z" fill="url(#b)" stroke="%s" stroke-width=".8"/>
<path d="M17 34H23L26 28L30 40L34 32L36 34H40" fill="none" stroke="%s" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`, tint(0.23), tone(0.43), tint(0.06), tone(0.28), tint(0.21), tint(0.73), tint(0.28), tint(0.94))))
}
