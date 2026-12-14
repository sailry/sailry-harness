package kit

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ProjectColors are the colors a project's appearance names, in the
// editor's order.
var ProjectColors = []string{"none", "blue", "indigo", "violet", "magenta", "red", "orange", "amber", "green", "teal", "cyan"}

// ProjectColor is the color an appearance names: none, or no name, is the muted text,
// the others their palette at 400 in dark and 600 in light, blue for a name
// it does not know.
func ProjectColor(c *ui.Context, name string) ui.Color {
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

// ProjectGlyph is a project's icon alone, in its color.
func ProjectGlyph(c *ui.Context, icon, color string, size float32) ui.Element {
	return ui.Icon(c, icons.Project(icon)).FontSize(size).Shrink(0).TextColor(ProjectColor(c, color))
}

// ProjectBadge shows a project's own glyph and color in a neutral metadata badge.
func ProjectBadge(c *ui.Context, icon, color, name string) ui.Element {
	return badgeWithGlyph(c, name, Neutral.color(theme.Of(c)), func(size float32) {
		ProjectGlyph(c, icon, color, size)
	})
}

// appearanceOpen keys whether an AppearancePicker's popover shows.
type appearanceOpen struct{}

// AppearancePicker is the project appearance control: a button showing the
// glyph in its color, opening a popover with the colors as round swatches
// over the icons, six a row, drawn in the chosen color.
func AppearancePicker(c *ui.Context, icon, color *string, disabled bool) ui.Element {
	p := theme.Of(c)
	label := i18n.T(c, "project_appearance")
	b := GhostLook(c, ui.ButtonBase(c).Label(label), false).Size(28, 28).Disabled(disabled)
	open := ui.Local(b, appearanceOpen{}, func() bool { return false })
	Tooltip(c, b, label)
	b.HasPopup(ui.PopupDialog).Expanded(*open).Children(func() { ProjectGlyph(c, *icon, *color, 14) }).
		OnClick(func() { *open = !*open })
	if disabled {
		*open = false
	}
	Popover(c, b, open, func() {
		ui.Column(c.Key("appearance")).Width(248).Padding(4).Gap(8).Children(func() {
			// Ten swatches with room between them. Indigo, between blue and
			// violet, is no longer offered; a project that has it keeps it
			// and sees it here.
			ui.Row(c.Key("colors")).Height(28).PaddingX(4).Gap(6).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
				for _, name := range ProjectColors {
					if name == "indigo" && *color != name {
						continue
					}
					tint := ProjectColor(c, name)
					swatch := ui.ButtonBase(c.Key(name)).Label(i18n.T(c, "project_color_"+name)).Size(18, 18).Radius(9).
						Background(tint).Center().Selected(*color == name)
					if *color == name {
						swatch.Border(1, p.Foreground).Children(func() { ui.Icon(c, icons.Check).FontSize(10).TextColor(p.Background) })
					}
					swatch.OnClick(func() { *color = name })
				}
			})
			tint := ProjectColor(c, *color)
			for row := 0; row < len(icons.Projects); row += 6 {
				ui.Row(c.Key(row)).Gap(4).Children(func() {
					for _, name := range icons.Projects[row:min(row+6, len(icons.Projects))] {
						Ghost(c.Key(name), i18n.T(c, "project_icon_"+name), *icon == name).Grow(1).Basis(0).Height(32).
							Children(func() { ui.Icon(c, icons.Project(name)).FontSize(16).TextColor(tint) }).
							OnClick(func() { *icon = name })
					}
				})
			}
		})
	})
	return b
}

// ProjectOverviewGlyph uses the theme accent for the default folder. The
// editor persists "folder" and "none" even for untouched projects.
func ProjectOverviewGlyph(c *ui.Context, icon, color string) {
	p := theme.Of(c)
	ink := p.Primary
	if color != "" && color != "none" {
		ink = ProjectColor(c, color)
	}
	if icon != "" && icon != "folder" {
		ui.Box(c).Size(49, 49).Radius(p.RadiusLg).Center().Shrink(0).Background(ink.Alpha(0.12)).Children(func() {
			ui.Icon(c, icons.Project(icon)).FontSize(32).TextColor(ink)
		})
		return
	}
	shade := p.Foreground
	if p.Dark {
		shade = p.Background
	}
	light := p.Tokens.TextLightSolid
	// Retain just the current palette in this window, including across tabs.
	type folderArt struct {
		ink, shade, light ui.Color
		image             *ui.SVG
	}
	art := ui.Local(c.Root(), "kit.project-overview-folder", func() folderArt { return folderArt{} })
	if art.image == nil || art.ink != ink || art.shade != shade || art.light != light {
		*art = folderArt{ink, shade, light, overviewFolder(ink, shade, light)}
	}
	ui.Image(c, art.image).Size(49, 49).Shrink(0).Fit(ui.Contain)
}

func overviewFolder(ink, shade, light ui.Color) *ui.SVG {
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
