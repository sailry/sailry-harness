package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ProjectGlyph is a project's icon alone, in its color.
func ProjectGlyph(c *ui.Context, icon, color string, size float32) ui.Element {
	return ui.Icon(icons.Project(icon)).Style(s.FontSize(size), s.Shrink(0), s.TextColor(func() s.Color { return ProjectColor(c, color) }))
}

// ProjectBadge shows a project's own glyph and color in a neutral metadata badge.
func ProjectBadge(c *ui.Context, icon, color, name string) ui.Element {
	return glyphBadge(name, s.Dynamic(func() s.Attr { return badgeColors(Neutral.color(theme.Of(c))) }), func(size float32) {
		ProjectGlyph(c, icon, color, size)
	})
}

// Keep the button and any open popover mounted when the language changes.
// Tooltip takes a string and unregisters its overlay on cleanup.
func localizedButton(c *ui.Context, b ui.Element, key string) ui.Element {
	ui.Watch(func() string { return i18n.T(c, key) }, func(label, _ string) {
		b.Label(label)
		Tooltip(c, b, label)
	})
	return b
}

// AppearancePicker edits the caller's draft without closing the panel on a choice.
func AppearancePicker(c *ui.Context, icon, color *ui.Signal[string], disabled bool) ui.Element {
	open := ui.NewSignal(false)
	b := localizedButton(c, Ghost(c, "", false), "project_appearance").Style(s.Size(28)).Disabled(disabled)
	b.HasPopup(ui.PopupDialog).Expanded(open).Children(func() {
		ui.Dynamic(func() { ProjectGlyph(c, icon.Get(), color.Get(), 14) })
	}).OnClick(func() { open.Set(!open.Peek()) })
	Popover(c, b, open, func(panel ui.Element) {
		ui.Column().Key("appearance").Style(s.Width(248), s.Padding(4), s.Gap(8)).Children(func() {
			ui.Row().Key("colors").Style(s.Height(28), s.PaddingX(4), s.Gap(6), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				for _, name := range ProjectColors {
					selected := func() bool { return color.Get() == name }
					swatch := func() {
						ui.ButtonBase().Key(name).Label(func() string { return i18n.T(c, "project_color_"+name) }).Selected(selected).AccessSelected(selected).Style(
							s.Size(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
							s.Background(func() s.Color { return ProjectColor(c, name) }),
							s.Dynamic(func() s.Attr {
								return s.Checked(s.BorderWidth(1), s.BorderColor(theme.Of(c).Foreground))
							}),
						).OnClick(func() { color.Set(name) }).Children(func() {
							ui.Show(selected, func() {
								ui.Icon(icons.Check).Style(s.FontSize(10), s.TextColor(func() s.Color { return theme.Of(c).Background }))
							})
						})
					}
					// Preserve saved indigo, but don't offer it to new projects.
					if name == "indigo" {
						ui.Show(selected, swatch)
					} else {
						swatch()
					}
				}
			})
			for row := 0; row < len(icons.Projects); row += 6 {
				ui.Row().Key(row).Style(s.Gap(4)).Children(func() {
					for _, name := range icons.Projects[row:min(row+6, len(icons.Projects))] {
						selected := func() bool { return icon.Get() == name }
						GhostLook(c, ui.ButtonBase().Label(func() string { return i18n.T(c, "project_icon_"+name) }), false).Key(name).Selected(selected).AccessSelected(selected).Style(
							s.Grow(1), s.Basis(0), s.Height(32), s.Dynamic(func() s.Attr {
								p := theme.Of(c)
								fill := p.Active
								if p.Dark && p.Variant == nil {
									fill = p.SelectionAccent()
								}
								return s.Checked(s.Background(fill))
							}),
						).Children(func() {
							ui.Icon(icons.Project(name)).Style(s.FontSize(16), s.TextColor(func() s.Color { return ProjectColor(c, color.Get()) }))
						}).OnClick(func() { icon.Set(name) })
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
	ink := func() s.Color {
		if color != "" && color != "none" {
			return ProjectColor(c, color)
		}
		return theme.Of(c).Primary
	}
	if icon != "" && icon != "folder" {
		ui.Box().Style(s.Size(49), s.Shrink(0), s.Radius(func() float32 { return theme.Of(c).RadiusLg }),
			s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color { return ink().Alpha(0.12) })).Children(func() {
			ui.Icon(icons.Project(icon)).Style(s.FontSize(32), s.TextColor(ink))
		})
		return
	}
	// The mounted image keeps the current palette's artwork until its theme changes.
	ui.Image(func() ui.ImageSource {
		p := theme.Of(c)
		shade := p.Foreground
		if p.Dark {
			shade = p.Background
		}
		return overviewFolder(ink(), shade, p.Tokens.TextLightSolid)
	}).Fit(ui.Contain).Style(s.Size(49), s.Shrink(0))
}
