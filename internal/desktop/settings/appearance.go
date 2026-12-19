//go:build !mygo1

package settings

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Conversation text sizes in DIPs, a pixel a step.
const (
	MinTextSize = 12
	MaxTextSize = 18
)

// Look is the appearance the Appearance page edits: UI state of the app,
// which a backend would persist as the reference's preferences.
type Look struct {
	Live        bool
	Busy        bool // the update check is running
	Actions     *AppearanceActions
	Theme       *string // the theme package's ID; empty is the built-in theme
	ColorScheme *string // built-in color scheme ID when Theme is empty
	Mode        *theme.Mode
	Effects     *bool // the theme's animated effects
	// Surfaces are the window materials' opacities the transparency
	// sliders set.
	Surfaces *theme.Surfaces
	// CustomBackground is an optional user-supplied window background image.
	CustomBackground *theme.CustomBackground
	// WelcomeCompact keeps the new session page to its greeting and
	// composer. Nil hides its row.
	WelcomeCompact *bool
}

// ThemePreviewHeight is a theme card's preview (h_24).
const ThemePreviewHeight = 96

// appearance shows interface sizing, color mode and effects, transparency,
// installed themes with their update and import actions, and whether the
// new session page is compact.
func appearance(c *ui.Context, look Look, m *Model) {
	kit.Group(c, "interface", i18n.T(c, "settings_interface"), "", nil, func() {
		kit.Card(c, func() {
			chosen := int(*look.Mode)
			if kit.SegmentedRow(c, "mode", i18n.T(c, "appearance_mode"), "", &chosen,
				i18n.T(c, "appearance_system"), i18n.T(c, "appearance_light"), i18n.T(c, "appearance_dark")) {
				*look.Mode = theme.Mode(chosen)
			}
			levels := make([]string, len(preferences.ViewZoomLevels))
			for i, level := range preferences.ViewZoomLevels {
				levels[i] = strconv.Itoa(int(level)) + "%"
			}
			kit.SegmentedRow(c, "view-size", i18n.T(c, "settings_view_size"), "", &m.ViewZoom, levels...)
			title := i18n.T(c, "settings_message_text_size")
			kit.WideRow(c, "text-size", title, "", func() {
				p := theme.Of(c)
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.StepSlider(c.Key("slider"), &m.TextSize, MinTextSize, MaxTextSize, 1).Label(title).Grow(1).Shrink(1).MinWidth(0)
					ui.Textf(c, "%dpx", int(m.TextSize+0.5)).FontSize(kit.RowFont).FontFeatures("tnum").Width(40).TextAlign(ui.End).TextColor(p.SurfaceForeground)
				})
			})
			kit.SwitchRow(c, "effects", i18n.T(c, "appearance_effects"), "", look.Effects)
			if look.WelcomeCompact != nil {
				kit.SwitchRow(c, "welcome-compact", i18n.T(c, "appearance_welcome_compact"), i18n.T(c, "appearance_welcome_compact_detail"), look.WelcomeCompact)
			}
		})
	})
	colorSchemes(c, look)
	customBackground(c, look)
	transparency(c, look.Surfaces)
	kit.Group(c, "packages", i18n.T(c, "appearance_packages"), "", func() {
		// Checking for updates asks the network; importing reads a file.
		kit.SecondaryBusy(c.Key("updates"), i18n.T(c, "plugins_check_updates"), look.Busy).OnClick(func() {
			if look.Actions != nil && look.Actions.CheckUpdates != nil {
				look.Actions.CheckUpdates()
				return
			}
			appearanceNotice(c, look.Live)
		})
		label := i18n.T(c, "appearance_import")
		kit.Primary(c.Key("import"), label, false).Children(func() { ui.Text(c, label).FontSize(kit.RowFont) }).OnClick(func() {
			if look.Actions != nil && look.Actions.Import != nil {
				look.Actions.Import()
				return
			}
			appearanceNotice(c, look.Live)
		})
	}, func() {
		cols := 3
		if w, _ := c.Size(); w > 0 {
			if w < 640 {
				cols = 1
			} else if w < 900 {
				cols = 2
			}
		}
		gallery := ui.Grid(c.Key("gallery")).Columns(cols).Gap(12).FillWidth()
		d := ui.Local(gallery, themeDetails{}, func() themeDetails { return themeDetails{} })
		d.live = look.Live
		d.actions = look.Actions
		gallery.Children(func() {
			for _, pkg := range theme.Packages() {
				themeCard(c, pkg, look, d)
			}
		})
		details(c, d, look)
		if pkg := d.removing; pkg != nil {
			open := true
			if Confirm(c, "remove-theme", &open, i18n.T(c, "appearance_uninstall"), i18n.T(c, "appearance_remove", "name", pkg.Name), i18n.T(c, "appearance_uninstall")) {
				if d.actions != nil && d.actions.Uninstall != nil {
					d.actions.Uninstall(pkg, func(ok bool) {
						if ok && *look.Theme == pkg.ID {
							apply(theme.Builtin, look)
						}
					})
				}
				open = false
			}
			if !open {
				d.removing = nil
			}
		}
		if look.Actions != nil && look.Actions.Preview != nil {
			imported := look.Actions.Preview
			if imported.Open && imported.Package != nil {
				if imported.details == nil {
					imported.details = &themeDetails{pkg: imported.Package, open: true, importing: imported}
				}
				details(c, imported.details, look)
				imported.Open = imported.details.open
			}
			if !imported.Open {
				look.Actions.Preview = nil
			}
		}
	})
}

// themeDetails is the theme whose details dialog shows, if any.
type themeDetails struct {
	live      bool
	actions   *AppearanceActions
	removing  *theme.Package
	pkg       *theme.Package
	open      bool
	license   bool // the license text unfolded
	importing *ThemeImport
}

func appearanceNotice(c *ui.Context, live bool) {
	if live {
		kit.Notify(c, "", i18n.T(c, "unavailable"))
	} else {
		notice(c)
	}
}

// apply makes pkg the theme.
func apply(pkg *theme.Package, look Look) {
	*look.Theme = pkg.ID
	if pkg == theme.Builtin {
		*look.Theme = ""
	}
	// Choosing a theme starts from its transparency preset; the sliders
	// adjust it from there.
	if look.Surfaces != nil {
		*look.Surfaces = pkg.Preset()
	}
}

// name is a package's name; the built-in theme's is translated.
func name(c *ui.Context, pkg *theme.Package) string {
	if pkg == theme.Builtin {
		return i18n.T(c, "settings_theme_builtin")
	}
	return pkg.Name
}

// themeCard is a gallery card: a ghost button with a 1 DIP border holding the
// theme's preview over a label row naming it, marked when selected. Clicking
// it applies the theme; its right-click menu is the system's: Apply, Details,
// Homepage, Export and Uninstall, the last two for installed packages (the
// built-in theme is not one).
func themeCard(c *ui.Context, pkg *theme.Package, look Look, d *themeDetails) {
	p := theme.Of(c)
	selected := theme.Find(*look.Theme) == pkg
	title := name(c, pkg)
	b := ui.ButtonBase(c.Key(pkg.ID)).Label(title).MinWidth(0).Radius(p.RadiusLg).Border(1, p.Border).Clip().
		Cursor(ui.CursorPointer).AccessSelected(selected)
	hovered := b.Hovered() || b.Pressed() || b.FocusWithin()
	if selected {
		b.Border(2, p.Primary)
	} else if hovered {
		b.Border(1, p.Foreground.Alpha(0.2))
	}
	footerBg := p.Surface
	if hovered {
		footerBg = p.Hover.Over(p.Surface)
	}
	b.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Children(func() {
			ThemeMiniature(c, pkg, p.Dark)
			ui.Row(c).FillWidth().Padding(10, 12).Gap(8).AlignItems(ui.Center).Background(footerBg).Children(func() {
				ui.Text(c, title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextColor(p.SurfaceForeground)
				if selected {
					ui.Icon(c, icons.CircleCheck).FontSize(16).TextColor(p.Primary).Label(i18n.T(c, "appearance_selected")).Shrink(0)
				} else {
					ui.Icon(c, icons.Palette).FontSize(16).TextColor(p.MutedForeground).Shrink(0)
				}
			})
		})
	}).OnClick(func() { apply(pkg, look) })
	installed := pkg != theme.Builtin
	if d.live {
		installed = d.actions != nil && d.actions.Installed != nil && d.actions.Installed(pkg.ID)
	}
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T(c, "appearance_select")).Checked(selected).Chosen() {
			apply(pkg, look)
		}
		if m.Item(i18n.T(c, "appearance_details")).Disabled(pkg == theme.Builtin).Chosen() {
			d.pkg, d.open, d.license = pkg, true, false
		}
		if m.Item(i18n.T(c, "appearance_homepage")).Disabled(pkg.Homepage == "").Chosen() {
			c.OpenURL(pkg.Homepage)
		}
		// Exporting writes a file and uninstalling removes the package.
		if m.Item(i18n.T(c, "appearance_export")).Disabled(!installed).Chosen() {
			if d.actions != nil && d.actions.Export != nil {
				d.actions.Export(pkg)
			} else {
				appearanceNotice(c, d.live)
			}
		}
		if m.Item(i18n.T(c, "appearance_uninstall")).Disabled(!installed).Chosen() {
			if d.actions != nil && d.actions.Uninstall != nil {
				d.removing = pkg
			} else {
				appearanceNotice(c, d.live)
			}
		}
	})
}

// ThemeMiniature is a theme in miniature in the current mode: its background and
// window art, a sidebar column with the emphasis dot and three rows, and a
// page with a title, a line and a composer.
func ThemeMiniature(c *ui.Context, pkg *theme.Package, dark bool) {
	t := theme.Preview(pkg, dark)
	art := t.Variant.Asset("background.window")
	if art == nil {
		art = t.Variant.Asset("background.content")
	}
	box := ui.Row(c).FillWidth().Height(ThemePreviewHeight).Background(t.Background).AlignItems(ui.Stretch).PassThrough()
	art.BindPreview(box)
	if art != nil {
		box.Draw(func(pt *ui.Painter, r ui.Rect) { kit.PreviewPicture(pt, art, r) })
	}
	box.Children(func() {
		ui.Column(c).Width(48).Padding(8).Gap(8).Background(t.Sidebar).Children(func() {
			ui.Box(c).Size(12, 12).Radius(6).Background(t.Primary)
			for range 3 {
				ui.Box(c).FillWidth().Height(4).Background(t.Foreground.Alpha(0.12))
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Padding(12).Gap(8).Children(func() {
			ui.Box(c).Width(64).MaxWidthPercent(100).Height(8).Radius(4).Background(t.Foreground.Alpha(0.3))
			ui.Box(c).FillWidth().Height(4).Background(t.Foreground.Alpha(0.1))
			ui.Spacer(c)
			ui.Row(c).Height(24).Padding(4).Radius(t.Radius).Background(t.Surface).Children(func() {
				ui.Spacer(c)
				ui.Box(c).Size(16, 16).Radius(8).Background(t.Primary)
			})
		})
	})
}

// details is a theme's details dialog: up to 640 wide, the name as its title,
// the theme in miniature light and dark side by side (stacked under 520), the
// description, the author, version and identifier, and the license folding
// its text, over Close and Apply.
func details(c *ui.Context, d *themeDetails, look Look) {
	if !d.open || d.pkg == nil {
		return
	}
	p := theme.Of(c)
	pkg := d.pkg
	title := name(c, pkg)
	w := min(width(c)-48, 640)
	kit.Dialog(c.Key("theme-details"), &d.open, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("body")).Shrink(1).MinHeight(0).Gap(16).Children(func() {
			cols := 2
			if w < 520 {
				cols = 1
			}
			ui.Grid(c.Key("previews")).Columns(cols).Gap(12).FillWidth().Children(func() {
				for _, dark := range []bool{false, true} {
					label := i18n.T(c, map[bool]string{false: "appearance_light", true: "appearance_dark"}[dark])
					ui.Column(c.Key(dark)).MinWidth(0).Radius(p.RadiusLg).Border(1, p.Border).Clip().Children(func() {
						ThemeMiniature(c, pkg, dark)
						ui.Text(c, label).FontSize(kit.RowFont).Padding(8, 12).TextColor(p.MutedForeground)
					})
				}
			})
			if pkg.Description != "" {
				ui.Text(c, pkg.Description).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			}
			kit.Group(c, "information", i18n.T(c, "appearance_information"), "", nil, func() {
				kit.Card(c, func() {
					info := func(key, label, value string) {
						kit.Row(c, key, label, "", func() {
							ui.Text(c, value).FontSize(kit.RowFont).Selectable().TextAlign(ui.End).MaxWidth((w - 88) * 0.55).
								TextColor(p.MutedForeground)
						})
					}
					info("author", i18n.T(c, "appearance_author"), pkg.License.Author)
					if pkg.Release != "" {
						info("version", i18n.T(c, "settings_version"), pkg.Release)
					} else {
						info("version", i18n.T(c, "appearance_format_version"), fmt.Sprint(pkg.Version))
					}
					info("id", i18n.T(c, "appearance_identifier"), pkg.ID)
				})
			})
			kit.Card(c, func() {
				parts := ui.CollapsibleBase(c, &d.license)
				parts.Trigger.FillWidth().MinHeight(48).Gap(12).Cursor(ui.CursorPointer).Children(func() {
					ui.Text(c, i18n.T(c, "settings_license")).FontSize(kit.RowFont).TextColor(p.SurfaceForeground)
					ui.Spacer(c)
					if pkg.License.Name != "" {
						ui.Text(c, pkg.License.Name).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					}
					ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(p.MutedForeground).Rotate(-90 * (1 - parts.Progress()))
				})
				parts.Panel(func() {
					ui.Text(c, pkg.License.Text).FontSize(kit.CaptionFont).Selectable().Padding(0, 0, 16, 0).TextColor(p.MutedForeground)
				})
			})
		})
		kit.DialogFooter(c, func() {
			kit.Secondary(c.Key("close"), i18n.T(c, "close")).OnClick(func() { d.open = false })
			if d.importing != nil {
				kit.PrimaryBusy(c.Key("install"), i18n.T(c, "plugins_install"), false, d.importing.Pending).OnClick(func() {
					d.importing.Pending = true
					d.importing.Install(func(ok bool) {
						d.importing.Pending = false
						if ok {
							d.importing.Open = false
						}
					})
				})
			} else {
				label := i18n.T(c, "appearance_select")
				kit.Primary(c.Key("apply"), label, false).Children(func() { ui.Text(c, label).FontSize(kit.RowFont).SingleLine() }).OnClick(func() { apply(pkg, look) })
			}
		})
	}).Width(w).Label(title)
}

// transparency is the container's and the window's opacity as sliders of
// transparency, 0 opaque to 100 at 45% opacity, their value after them.
func transparency(c *ui.Context, s *theme.Surfaces) {
	p := theme.Of(c)
	kit.Group(c, "transparency", i18n.T(c, "appearance_transparency"), "", nil, func() {
		kit.Card(c, func() {
			for _, row := range []struct {
				key     string
				opacity *float32
			}{{"appearance_main_transparency", &s.Main}, {"appearance_sidebar_transparency", &s.Sidebar}} {
				title := i18n.T(c, row.key)
				kit.WideRow(c, row.key, title, "", func() {
					v := float64(1-*row.opacity) * 100 / 0.55
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						if ui.Slider(c.Key("slider"), &v, 0, 100).Label(title).Grow(1).Shrink(1).MinWidth(0).Changed() {
							*row.opacity = float32(1 - v*0.55/100)
						}
						ui.Textf(c, "%d%%", int(v+0.5)).FontSize(kit.RowFont).FontFeatures("tnum").Width(40).TextAlign(ui.End).TextColor(p.SurfaceForeground)
					})
				})
			}
			// How much the columns blur a theme's window art, 0 to 100.
			title := i18n.T(c, "appearance_blur")
			kit.WideRow(c, "appearance_blur", title, "", func() {
				v := float64(s.Blur) * 100
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("slider"), &v, 0, 100).Label(title).Grow(1).Shrink(1).MinWidth(0).Changed() {
						s.Blur = float32(v / 100)
					}
					ui.Textf(c, "%d%%", int(v+0.5)).FontSize(kit.RowFont).FontFeatures("tnum").Width(40).TextAlign(ui.End).TextColor(p.SurfaceForeground)
				})
			})
		})
	})
}

func colorSchemes(c *ui.Context, look Look) {
	if look.ColorScheme == nil {
		return
	}
	p := theme.Of(c)
	dark := p.Dark
	kit.Group(c, "color-schemes", i18n.T(c, "appearance_color_schemes"), "", nil, func() {
		const gap, minWidth = 18, 140
		grid := ui.Grid(c.Key("scheme-grid")).Gap(gap).FillWidth()
		// The sidebar and zoom can leave only a fraction of the window for settings.
		w := grid.LayoutBounds().W
		if w == 0 {
			w, _ = c.Size()
		}
		cols := max(1, min(4, int((w+gap)/(minWidth+gap))))
		grid.Columns(cols).Children(func() {
			for _, sc := range theme.ColorSchemes() {
				scheme := sc
				preview := theme.SchemeLook(scheme.ID, dark)
				label := i18n.T(c, scheme.LabelKey)
				selected := (look.Theme == nil || *look.Theme == "") && *look.ColorScheme == scheme.ID
				tile := ui.ButtonBase(c.Key("scheme-" + scheme.ID)).Label(label).AccessSelected(selected).
					FillWidth().MinWidth(0).Cursor(ui.CursorPointer)
				fill := p.Surface.Over(p.Background)
				edge, weight := p.Foreground.Alpha(.075), float32(1)
				if tile.Hovered() || tile.Pressed() {
					fill = p.Hover.Over(fill)
					edge = p.Foreground.Alpha(.18)
				}
				if selected {
					edge, weight = p.Primary, 2
				} else if tile.FocusVisible() {
					edge, weight = p.Ring, 2
				}
				// The preview and its caption share one clipped button. A painted
				// ring keeps both parts still on hover, focus and selection.
				tile.Radius(p.RadiusLg).Clip().Background(fill).DrawOver(func(pt *ui.Painter, r ui.Rect) {
					pt.Stroke(r, edge, p.RadiusLg, weight)
				}).Children(func() {
					ui.Column(c).FillWidth().MinWidth(0).PassThrough().Children(func() {
						ui.Box(c.Key("mini")).FillWidth().Height(96).Draw(func(pt *ui.Painter, bounds ui.Rect) {
							drawSchemePreview(pt, bounds, preview)
						})
						ui.Row(c.Key("footer")).FillWidth().MinHeight(42).Padding(8, 12).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextColor(p.Foreground)
							ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
								if selected {
									ui.Icon(c, icons.CircleCheck).FontSize(16).TextColor(p.Primary)
								}
							})
						})
					})
				}).OnClick(func() {
					wasPackage := look.Theme != nil && *look.Theme != ""
					if look.Theme != nil {
						*look.Theme = ""
					}
					*look.ColorScheme = scheme.ID
					if wasPackage && look.Surfaces != nil {
						*look.Surfaces = theme.DefaultSurfaces
					}
				})
			}
		})
	})
}

// Use the same rail and pane as the live workspace, independent of the
// current scheme. The button clips the top corners of the preview.
func drawSchemePreview(pt *ui.Painter, r ui.Rect, p *theme.Palette) {
	if r.W < 72 || r.H < 64 {
		return
	}
	pt.Fill(r, p.TitleBar, 0)
	side := r.W * 0.29
	ink := p.SidebarForeground
	for i, width := range []float32{0.67, 1, 0.83} {
		pt.Fill(ui.Rect{X: r.X + 9, Y: r.Y + 13 + float32(i)*10, W: (side - 17) * width, H: 4.5}, ink.Alpha(0.19), 3)
	}
	pane := ui.Rect{X: r.X + side, Y: r.Y + 7, W: r.W - side - 7, H: r.H - 14}
	pt.Shadow(pane, 7, 0, 1, 3, 0, p.Backdrop().Alpha(0.10))
	pt.Fill(pane, p.Sidebar, 7)
	if p.Dark {
		pt.Stroke(pane, p.Tokens.TextBase.Alpha(.06), 7, .5)
	}
	x, w := pane.X+9, pane.W-18
	pt.Fill(ui.Rect{X: x, Y: pane.Y + 11, W: w * 0.58, H: 5}, p.Foreground.Alpha(0.40), 3)
	pt.Fill(ui.Rect{X: x, Y: pane.Y + 21, W: w * 0.83, H: 4}, p.Foreground.Alpha(0.14), 2)
	input := ui.Rect{X: x, Y: pane.Y + pane.H - 27, W: w, H: 18}
	pt.Fill(input, p.Foreground.Alpha(0.055), 6)
	pt.Fill(ui.Rect{X: x + w - 13, Y: input.Y + 4.5, W: 9, H: 9}, p.Primary, 4.5)
}

func customBackground(c *ui.Context, look Look) {
	if look.CustomBackground == nil {
		return
	}
	bg := look.CustomBackground
	p := theme.Of(c)
	hasImage := bg.File != ""
	choose := func() {
		if look.Actions != nil && look.Actions.ChooseBackground != nil {
			look.Actions.ChooseBackground()
			return
		}
		appearanceNotice(c, look.Live)
	}
	chooseKey := "appearance_background_choose"
	if hasImage {
		chooseKey = "appearance_background_change"
	}
	kit.Group(c, "custom-background", i18n.T(c, "appearance_background"), "", func() {
		if hasImage {
			kit.Secondary(c.Key("clear-bg"), i18n.T(c, "appearance_background_clear")).OnClick(func() {
				if look.Actions != nil && look.Actions.ClearBackground != nil {
					look.Actions.ClearBackground()
					return
				}
				bg.File = ""
			})
		}
		kit.Secondary(c.Key("choose-bg"), i18n.T(c, chooseKey)).OnClick(choose)
	}, func() {
		if !hasImage {
			drop := ui.ButtonBase(c.Key("bg-empty")).Label(i18n.T(c, "appearance_background_choose")).FillWidth().Height(88).
				Radius(p.RadiusLg).Border(1, kit.DashedBorder(p)).BorderStyle(ui.BorderDashed).Center().Gap(8).Cursor(ui.CursorPointer)
			if drop.Hovered() {
				drop.Background(p.Hover)
			}
			drop.Children(func() {
				ui.Icon(c, icons.Image).FontSize(18).TextColor(p.MutedForeground).Shrink(0)
				ui.Text(c, i18n.T(c, "appearance_background_empty")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			}).OnClick(choose)
			return
		}
		kit.Card(c, func() {
			norm := bg.Normalized()
			bmp := theme.CustomBackgroundBitmap(norm.File)
			kit.Bleed(c, "bg-banner", func() {
				if bmp != nil {
					dark := p.Dark
					ui.Box(c.Key("bg-preview")).Margin(0, -16).Height(112).Background(p.Background).Clip().Draw(func(pt *ui.Painter, r ui.Rect) {
						kit.PaintCover(pt, bmp, r, norm.Opacity)
						if dark && norm.AutoDim && norm.Dim > 0 {
							pt.Fill(r, ui.Hex("#000000").Alpha(norm.Dim), 0)
						}
					})
				} else {
					ui.Row(c.Key("bg-loading")).Margin(0, -16).Height(112).Background(p.Muted.Alpha(0.35)).Center().Gap(8).Children(func() {
						ui.Icon(c, icons.Image).FontSize(20).TextColor(p.MutedForeground).Shrink(0)
					})
				}
			})
			kit.SwitchRow(c, "bg-auto-dim", i18n.T(c, "appearance_background_auto_dim"), i18n.T(c, "appearance_background_auto_dim_detail"), &bg.AutoDim)
			if bg.AutoDim {
				dimTitle := i18n.T(c, "appearance_background_dim")
				kit.WideRow(c, "bg-dim", dimTitle, "", func() {
					v := float64(norm.Dim) * 100
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						if ui.Slider(c.Key("slider"), &v, 0, 85).Label(dimTitle).Grow(1).Shrink(1).MinWidth(0).Changed() {
							bg.Dim = float32(v / 100)
						}
						ui.Textf(c, "%d%%", int(v+0.5)).FontSize(kit.RowFont).FontFeatures("tnum").Width(40).TextAlign(ui.End).TextColor(p.SurfaceForeground)
					})
				})
			}
			opTitle := i18n.T(c, "appearance_background_opacity")
			kit.WideRow(c, "bg-opacity", opTitle, "", func() {
				v := float64(norm.Opacity) * 100
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("slider"), &v, 10, 100).Label(opTitle).Grow(1).Shrink(1).MinWidth(0).Changed() {
						bg.Opacity = float32(v / 100)
					}
					ui.Textf(c, "%d%%", int(v+0.5)).FontSize(kit.RowFont).FontFeatures("tnum").Width(40).TextAlign(ui.End).TextColor(p.SurfaceForeground)
				})
			})
		})
	})
}
