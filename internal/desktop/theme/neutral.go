package theme

import (
	"math"

	"github.com/sailry/sailry-harness/internal/desktop/style"
)

// workspaceColors maps the default surfaces to the neutral ramp.
func (p *Palette) workspaceColors() {
	t := p.Tokens
	p.TitleBar, p.Background, p.Border = t.BgLayout, t.BgContainer, t.Border
	p.MutedForeground = t.TextSecondary
	if p.Dark {
		// A quieter outer band separates the panes without a heavy outline.
		p.TitleBar = t.BgContainer.Mix(t.BgLayout, .15)
		p.Background = t.FillQuaternary.Over(t.BgElevated)
		p.Border = t.FillSecondary.Over(p.Background)
		p.MutedForeground = t.TextSecondary.Mix(t.TextTertiary, 0.25)
	}
	p.Sidebar, p.SwitchThumb = p.Background, p.Background
	p.SidebarBorder, p.TitleBarBorder, p.Input = p.Border, p.Border, p.Border
	p.workspaceSelection()
}

// Mark the active destination with the theme accent. Tabs and transient
// controls retain their neutral selection surface.
func (p *Palette) workspaceSelection() {
	p.TabActive, p.TabActiveText = p.SelectionAccent(), p.Foreground
	p.SidebarAccent = p.Primary.Alpha(0.13)
	if !p.Dark {
		p.SidebarAccent = p.Primary.Alpha(0.085)
	}
	// Some schemes use a very light primary. Keep as much of its hue as
	// possible while meeting text contrast on both navigation surfaces.
	rail, sidebar := p.SidebarAccent.Over(p.TitleBar), p.SidebarAccent.Over(p.Sidebar)
	ink := p.Primary
	target := style.RGB(0, 0, 0)
	if p.Dark {
		target = style.RGB(255, 255, 255)
	}
	for step := 1; step <= 20 && min(contrast(ink, rail), contrast(ink, sidebar)) < 4.5; step++ {
		ink = p.Primary.Mix(target, float32(step)/20)
	}
	p.SidebarAccentForeground = ink
}

// linear is an sRGB color's linear components.
func linear(c style.Color) [3]float64 {
	var out [3]float64
	for i, v := range [3]uint8{c.R, c.G, c.B} {
		f := float64(v) / 255
		if f <= 0.04045 {
			out[i] = f / 12.92
		} else {
			out[i] = math.Pow((f+0.055)/1.055, 2.4)
		}
	}
	return out
}

// contrast is the WCAG contrast ratio of two opaque colors.
func contrast(a, b style.Color) float64 {
	luminance := func(c style.Color) float64 {
		l := linear(c)
		return 0.2126*l[0] + 0.7152*l[1] + 0.0722*l[2]
	}
	hi, lo := luminance(a), luminance(b)
	if hi < lo {
		hi, lo = lo, hi
	}
	return (hi + 0.05) / (lo + 0.05)
}

// neutral supplies the common Kit colors, mapped directly from
// Lobe MyGo (@lobehub/ui 6.15.2) light and dark tokens. A package overlays
// them key by key, so what it leaves out keeps these values.
func neutral(dark bool) map[string]string {
	base, titleBar, fg, mfg, muted := "#ffffff", "#f8f8f8", "#1f1f1f", "#8a8a8a", "#666666"
	surface, inset, hover, active, border := "#00000008", "#00000010", "#00000016", "#0000001f", "#e6e6e6"
	titleBarBorder := "#e0e0e0"
	box, button, sliderThumb := "#f5f5f5", "#00000000", "#ffffff"
	m := map[string]string{
		"sidebar.background":               "#f8f8f8",
		"border":                           border,
		"sidebar.border":                   "#e0e0e0",
		"popover.background":               "#ffffff",
		"primary.background":               "#0559ff",
		"primary.hover.background":         "#044ee0",
		"primary.active.background":        "#0343c2",
		"primary.foreground":               "#ffffff",
		"button.primary.background":        "#000000",
		"button.primary.hover.background":  "#000000bf",
		"button.primary.active.background": "#000000f2",
		"button.primary.foreground":        "#ffffff",
		"link":                             "#0060cc",
		"selection.background":             "#0000001f",
		"tab.active.background":            "#ffffff",
		"tab.active.foreground":            "#1f1f1f",
	}
	if dark {
		base, titleBar, fg, mfg, muted = "#161616", "#080808", "#d9d9d9", "#6b6b6b", "#8f8f8f"
		surface, inset, hover, active, border = "#ffffff05", "#ffffff0f", "#ffffff12", "#ffffff1c", "#262626"
		titleBarBorder = border
		box, button, sliderThumb = "#ffffff0f", surface, fg
		m = map[string]string{
			"sidebar.background":               "#161616",
			"border":                           border,
			"sidebar.border":                   border,
			"popover.background":               "#1e1e1e",
			"primary.background":               "#82c1f1",
			"primary.hover.background":         "#9cd0f5",
			"primary.active.background":        "#6bb2e8",
			"primary.foreground":               "#111111",
			"button.primary.background":        "#d4d4d4",
			"button.primary.hover.background":  "#e0e0e0",
			"button.primary.active.background": "#c4c4c4",
			"button.primary.foreground":        "#111111",
			"link":                             "#4cb3ff",
			"selection.background":             "#ffffff29",
			"tab.active.background":            "#2d2d2d",
			"tab.active.foreground":            fg,
		}
	}
	for k, v := range map[string]string{
		"background": base, "title_bar.background": titleBar,
		"foreground": fg, "accent.foreground": fg, "group_box.foreground": fg,
		"group_box.title.foreground": fg, "popover.foreground": fg, "secondary.foreground": fg,
		"button.secondary.foreground": fg, "sidebar.foreground": fg,
		"sidebar.accent.foreground": fg, "caret": fg,
		"progress.bar.background": fg,
		"muted.foreground":        muted, "ring": mfg, "slider.background": mfg,
		"scrollbar.thumb.hover.background": mfg,
		"group_box.background":             box, "button.background": button, "button.secondary.background": button,
		"list.background": surface, "table.background": surface,
		"secondary.background": surface,
		"muted.background":     inset,
		"accent.background":    hover, "list.hover.background": hover,
		"secondary.hover.background":         hover,
		"button.secondary.hover.background":  hover,
		"secondary.active.background":        active,
		"button.secondary.active.background": active,
		"input.border":                       border, "title_bar.border": titleBarBorder,
		"tab.background":          "#00000000",
		"slider.thumb.background": sliderThumb,
	} {
		m[k] = v
	}
	return m
}

// fallbacks are the keys Kit resolves from another key when neither the
// package nor the neutral theme sets them: links take the emphasis color
// and the switch thumb the background.
var fallbacks = [][2]string{
	{"link", "primary.background"},
	{"switch.thumb.background", "background"},
}

var white = style.Hex("#ffffff")

// base are the five accent colors from Lobe MyGo's light and dark token sets:
// Blue, Green, Gold/Yellow, Magenta, and Orange.
var base = map[bool][5]style.Color{
	false: {lightTokens.Blue, lightTokens.Green, lightTokens.Gold, lightTokens.Magenta, lightTokens.Orange},
	true:  {darkTokens.Blue, darkTokens.Green, darkTokens.Yellow, darkTokens.Magenta, darkTokens.Orange},
}

// charts are the built-in theme's categorical chart colors, chart.1 to
// chart.8: amber, blue, emerald, violet, rose, cyan, pink and a neutral gray
// for what is left over. The first five are the hues the reference sets
// (amber, blue, emerald, violet and rose 500). Each mode's set is tuned for
// its surfaces: at least 3:1 against the popover and the background, a
// narrow band of lightness and one saturation so no entry stands out, and
// the lightness staggered inside that band so that every pair also differs
// without red or green vision. Rose leans toward pink so it is not the
// danger red.
var charts = map[bool][ChartColors]style.Color{
	false: {style.Hex("#d07c06"), style.Hex("#3e90fd"), style.Hex("#099562"), style.Hex("#7e5bd6"), style.Hex("#ec5a78"), style.Hex("#0886a4"), style.Hex("#cd67ce"), style.Hex("#8b9198")},
	true:  {style.Hex("#f89a2b"), style.Hex("#77b0fe"), style.Hex("#02b77f"), style.Hex("#a284f3"), style.Hex("#ff7c92"), style.Hex("#01afc6"), style.Hex("#e782d6"), style.Hex("#b9bec6")},
}

// chartKeys are the chart colors a theme package may set, in order.
var chartKeys = [...]string{"chart.1", "chart.2", "chart.3", "chart.4", "chart.5"}

// series is the order the application's own charts take the chart colors
// in: blue first, as the emphasis color, then violet, emerald, amber, rose,
// cyan, pink and the gray.
var series = [ChartColors]int{1, 3, 2, 0, 4, 5, 6, 7}

// Tints are the emblem gradients, top to bottom, under OnTint glyphs.
var Tints = [][2]style.Color{
	{style.Hex("#3da9fc"), style.Hex("#2580f4")}, // blue
	{style.Hex("#9b7cf8"), style.Hex("#7250e3")}, // violet
	{style.Hex("#35c5a9"), style.Hex("#199b87")}, // teal
	{style.Hex("#f9b74e"), style.Hex("#e68926")}, // amber
	{style.Hex("#9398a3"), style.Hex("#656a75")}, // gray
}

// OnTint is the glyph color over Tints.
var OnTint = white

// Identicon are an agent mark's colors, in its order: Kit's cyan, blue, pink,
// amber, teal, violet, orange and indigo at 400 (dark) and 600 (light).
var Identicon = [8][2]style.Color{
	{style.Hex("#22d3ee"), style.Hex("#0891b2")}, {style.Hex("#60a5fa"), style.Hex("#2563eb")},
	{style.Hex("#f472b6"), style.Hex("#db2777")}, {style.Hex("#fbbf24"), style.Hex("#d97706")},
	{style.Hex("#2dd4bf"), style.Hex("#0d9488")}, {style.Hex("#a78bfa"), style.Hex("#7c3aed")},
	{style.Hex("#fb923c"), style.Hex("#ea580c")}, {style.Hex("#818cf8"), style.Hex("#4f46e5")},
}

// Opacity is white at alpha a, the tint that fades a picture.
func Opacity(a float32) style.Color { return white.Alpha(a) }

// fields maps the theme.colors keys the application paints with onto their
// Palette fields. A package may set the other keys of themeColorKeys; they
// color nothing here.
var fields = map[string]func(*Palette) *style.Color{
	"background":                         func(p *Palette) *style.Color { return &p.Background },
	"foreground":                         func(p *Palette) *style.Color { return &p.Foreground },
	"muted.foreground":                   func(p *Palette) *style.Color { return &p.MutedForeground },
	"muted.background":                   func(p *Palette) *style.Color { return &p.Muted },
	"title_bar.background":               func(p *Palette) *style.Color { return &p.TitleBar },
	"title_bar.border":                   func(p *Palette) *style.Color { return &p.TitleBarBorder },
	"sidebar.background":                 func(p *Palette) *style.Color { return &p.Sidebar },
	"sidebar.foreground":                 func(p *Palette) *style.Color { return &p.SidebarForeground },
	"sidebar.border":                     func(p *Palette) *style.Color { return &p.SidebarBorder },
	"sidebar.accent.foreground":          func(p *Palette) *style.Color { return &p.SidebarAccentForeground },
	"group_box.background":               func(p *Palette) *style.Color { return &p.Surface },
	"group_box.foreground":               func(p *Palette) *style.Color { return &p.SurfaceForeground },
	"group_box.title.foreground":         func(p *Palette) *style.Color { return &p.SurfaceTitle },
	"popover.background":                 func(p *Palette) *style.Color { return &p.Popover },
	"popover.foreground":                 func(p *Palette) *style.Color { return &p.PopoverForeground },
	"border":                             func(p *Palette) *style.Color { return &p.Border },
	"input.border":                       func(p *Palette) *style.Color { return &p.Input },
	"ring":                               func(p *Palette) *style.Color { return &p.Ring },
	"link":                               func(p *Palette) *style.Color { return &p.Link },
	"primary.background":                 func(p *Palette) *style.Color { return &p.Primary },
	"primary.foreground":                 func(p *Palette) *style.Color { return &p.PrimaryForeground },
	"primary.hover.background":           func(p *Palette) *style.Color { return &p.PrimaryHover },
	"primary.active.background":          func(p *Palette) *style.Color { return &p.PrimaryActive },
	"button.primary.background":          func(p *Palette) *style.Color { return &p.ButtonPrimary },
	"button.primary.foreground":          func(p *Palette) *style.Color { return &p.OnPrimary },
	"button.primary.hover.background":    func(p *Palette) *style.Color { return &p.ButtonPrimaryHi },
	"button.primary.active.background":   func(p *Palette) *style.Color { return &p.ButtonPrimaryActive },
	"accent.background":                  func(p *Palette) *style.Color { return &p.Hover },
	"accent.foreground":                  func(p *Palette) *style.Color { return &p.HoverForeground },
	"secondary.background":               func(p *Palette) *style.Color { return &p.Secondary },
	"secondary.foreground":               func(p *Palette) *style.Color { return &p.SecondaryForeground },
	"secondary.hover.background":         func(p *Palette) *style.Color { return &p.SecondaryHover },
	"secondary.active.background":        func(p *Palette) *style.Color { return &p.Active },
	"button.background":                  func(p *Palette) *style.Color { return &p.Button },
	"button.secondary.background":        func(p *Palette) *style.Color { return &p.ButtonSecondary },
	"button.secondary.foreground":        func(p *Palette) *style.Color { return &p.ButtonSecondaryForeground },
	"button.secondary.hover.background":  func(p *Palette) *style.Color { return &p.ButtonSecondaryHover },
	"button.secondary.active.background": func(p *Palette) *style.Color { return &p.ButtonSecondaryActive },
	"tab.background":                     func(p *Palette) *style.Color { return &p.Tab },
	"tab.active.background":              func(p *Palette) *style.Color { return &p.TabActive },
	"tab.active.foreground":              func(p *Palette) *style.Color { return &p.TabActiveText },
	"switch.thumb.background":            func(p *Palette) *style.Color { return &p.SwitchThumb },
	"slider.background":                  func(p *Palette) *style.Color { return &p.Slider },
	"slider.thumb.background":            func(p *Palette) *style.Color { return &p.SliderThumb },
	"progress.bar.background":            func(p *Palette) *style.Color { return &p.Progress },
	"scrollbar.thumb.hover.background":   func(p *Palette) *style.Color { return &p.ScrollbarThumbHover },
	"selection.background":               func(p *Palette) *style.Color { return &p.Selection },
	"caret":                              func(p *Palette) *style.Color { return &p.Caret },
	"list.background":                    func(p *Palette) *style.Color { return &p.List },
	"list.hover.background":              func(p *Palette) *style.Color { return &p.ListHover },
	"table.background":                   func(p *Palette) *style.Color { return &p.Table },
}
