package settings

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/style"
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
	Changed     func()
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
	changed := look.notify
	kit.Group(c, "interface", i18n.T(c, "settings_interface"), "", nil, func() {
		kit.Card(c, func() {
			chosen := int(*look.Mode)
			mode := ui.NewSignal(chosen)
			kit.SegmentedRow(c, "mode", i18n.T(c, "appearance_mode"), "", mode,
				i18n.T(c, "appearance_system"), i18n.T(c, "appearance_light"), i18n.T(c, "appearance_dark")).OnChange(func() {
				*look.Mode = theme.Mode(mode.Peek())
				changed()
			})
			levels := make([]string, len(preferences.ViewZoomLevels))
			for i, level := range preferences.ViewZoomLevels {
				levels[i] = strconv.Itoa(int(level)) + "%"
			}
			kit.SegmentedRow(c, "view-size", i18n.T(c, "settings_view_size"), "", bind(&m.ViewZoom, changed), levels...)
			title := i18n.T(c, "settings_message_text_size")
			kit.WideRow(c, "text-size", title, "", func() {
				p := theme.Of(c)
				ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					textSize := bind(&m.TextSize, changed)
					ui.StepSlider(textSize, MinTextSize, MaxTextSize, 1).Key("slider").Label(title).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
					ui.Text(func() string { return fmt.Sprintf("%dpx", int(textSize.Get()+0.5)) }).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.Width(40), style.TextAlign(style.End), style.TextColor(p.SurfaceForeground))
				})
			})
			kit.SwitchRow(c, "effects", i18n.T(c, "appearance_effects"), "", bind(look.Effects, changed))
			if look.WelcomeCompact != nil {
				kit.SwitchRow(c, "welcome-compact", i18n.T(c, "appearance_welcome_compact"), i18n.T(c, "appearance_welcome_compact_detail"), bind(look.WelcomeCompact, changed))
			}
		})
	})
	colorSchemes(c, look)
	if bg := look.CustomBackground; bg != nil {
		type backgroundKey struct {
			file string
			auto bool
		}
		ui.DynamicOn(func() backgroundKey { m.observe(); return backgroundKey{bg.File, bg.AutoDim} }, func(backgroundKey) { customBackground(c, look, m) })
	}
	transparency(c, look.Surfaces, changed)
	themePackages(c, look, m)
}

func themePackages(c *ui.Context, look Look, m *Model) {
	d := &m.view.theme
	d.refresh = m.Refresh
	kit.Group(c, "packages", i18n.T(c, "appearance_packages"), "", func() {
		busy := ObserveValue(m, func() bool { return m.Busy[BusyThemes] })
		ui.Dynamic(func() {
			kit.SecondaryBusy(c, i18n.T(c, "plugins_check_updates"), busy()).Key("updates").OnClick(func() {
				if a := m.AppearanceActions; a != nil && a.CheckUpdates != nil {
					a.CheckUpdates()
					return
				}
				appearanceNotice(c, look.Live)
			})
		})
		label := i18n.T(c, "appearance_import")
		kit.Primary(c, label, false).Key("import").Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) }).OnClick(func() {
			if a := m.AppearanceActions; a != nil && a.Import != nil {
				a.Import()
				return
			}
			appearanceNotice(c, look.Live)
		})
	}, func() {
		columns := func() style.TrackList {
			cols := 3
			if w := c.Size().Get().Width; w > 0 {
				if w < 640 {
					cols = 1
				} else if w < 900 {
					cols = 2
				}
			}
			return style.Repeat(cols, style.Fr(1))
		}
		packages := ObserveRows(m, theme.Packages)
		selected := ObserveValue(m, func() *theme.Package { return theme.Find(*look.Theme) })
		ui.Box().Key("gallery").Style(style.Columns(columns), style.Gap(12), style.Width(style.Fill)).Children(func() {
			ui.For(packages, func(pkg *theme.Package) string { return pkg.ID }, func(pkg *theme.Package) {
				active := ui.NewMemo(func() bool { return selected() == pkg })
				ui.Dynamic(func() { themeCard(c, pkg, look, m, active.Get()) })
			})
		})
	})
	type dialogState struct {
		open          bool
		pkg, removing *theme.Package
	}
	dialog := ObserveValue(m, func() dialogState { return dialogState{d.open, d.pkg, d.removing} })
	ui.Dynamic(func() {
		state := dialog()
		details(c, d, look)
		if pkg := state.removing; pkg != nil {
			Confirm(c, "remove-theme", new(true), i18n.T(c, "appearance_uninstall"), i18n.T(c, "appearance_remove", "name", pkg.Name), i18n.T(c, "appearance_uninstall"), func(yes bool) {
				d.removing = nil
				defer m.Refresh()
				if a := m.AppearanceActions; yes && a != nil && a.Uninstall != nil {
					a.Uninstall(pkg, func(ok bool) {
						if ok && *look.Theme == pkg.ID {
							apply(theme.Builtin, look)
						}
					})
				}
			})
		}
	})
	type importState struct {
		preview       *ThemeImport
		pkg           *theme.Package
		open, pending bool
	}
	importing := ObserveValue(m, func() importState {
		if a := m.AppearanceActions; a != nil && a.Preview != nil {
			p := a.Preview
			return importState{p, p.Package, p.Open && (p.details == nil || p.details.open), p.Pending}
		}
		return importState{}
	})
	ui.Dynamic(func() {
		state := importing()
		imported := state.preview
		if imported == nil {
			return
		}
		if !state.open {
			imported.Open = false
			m.AppearanceActions.Preview = nil
			return
		}
		if imported.Package != nil {
			if imported.details == nil || imported.details.pkg != imported.Package {
				imported.details = &themeDetails{pkg: imported.Package, open: true, importing: imported, refresh: m.Refresh}
			}
			details(c, imported.details, look)
		}
	})
}

// themeDetails is the theme whose details dialog shows, if any.
type themeDetails struct {
	refresh   func()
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

func (look Look) notify() {
	if look.Changed != nil {
		look.Changed()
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
	look.notify()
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
func themeCard(c *ui.Context, pkg *theme.Package, look Look, model *Model, selected bool) {
	p := theme.Of(c)
	d := &model.view.theme
	title := name(c, pkg)
	b := ui.ButtonBase().Key(pkg.ID).Label(title).Style(style.MinWidth(0), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Border), style.Overflow(style.Clip), style.Cursor(style.CursorPointer)).AccessSelected(selected)
	if selected {
		b.Style(style.BorderWidth(2), style.BorderColor(p.Primary))
	} else {
		edge := style.BorderColor(p.Foreground.Alpha(.2))
		b.Style(style.Hover(edge), style.Pressed(edge), style.FocusWithin(edge))
	}
	hover := ui.NewSignal(false)
	b.OnHover(hover.Set)
	footerBg := func() style.Color {
		if hover.Get() || b.FocusWithin() {
			return p.Hover.Over(p.Surface)
		}
		return p.Surface
	}
	b.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
			ThemeMiniature(c, pkg, p.Dark)
			ui.Row().Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(8), style.Align(style.Center), style.Background(footerBg)).Children(func() {
				ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.SurfaceForeground))
				if selected {
					ui.Icon(icons.CircleCheck).Style(style.FontSize(16), style.TextColor(p.Primary)).Label(i18n.T(c, "appearance_selected")).Style(style.Shrink(0))
				} else {
					ui.Icon(icons.Palette).Style(style.FontSize(16), style.TextColor(p.MutedForeground), style.Shrink(0))
				}
			})
		})
	}).OnClick(func() { apply(pkg, look); d.refresh() })
	b.ContextMenu(func(m *ui.Menu) {
		installed := pkg != theme.Builtin
		if look.Live {
			a := model.AppearanceActions
			installed = a != nil && a.Installed != nil && a.Installed(pkg.ID)
		}
		m.Item(i18n.T(c, "appearance_select")).Checked(selected).OnClick(func() {
			defer d.refresh()
			apply(pkg, look)
		})
		m.Item(i18n.T(c, "appearance_details")).Disabled(pkg == theme.Builtin).OnClick(func() {
			defer d.refresh()
			d.pkg, d.open, d.license = pkg, true, false
		})
		m.Item(i18n.T(c, "appearance_homepage")).Disabled(pkg.Homepage == "").OnClick(func() {
			defer d.refresh()
			c.OpenURL(pkg.Homepage)
		})
		// Exporting writes a file and uninstalling removes the package.
		m.Item(i18n.T(c, "appearance_export")).Disabled(!installed).OnClick(func() {
			defer d.refresh()
			if a := model.AppearanceActions; a != nil && a.Export != nil {
				a.Export(pkg)
			} else {
				appearanceNotice(c, look.Live)
			}
		})
		m.Item(i18n.T(c, "appearance_uninstall")).Disabled(!installed).OnClick(func() {
			defer d.refresh()
			if a := model.AppearanceActions; a != nil && a.Uninstall != nil {
				d.removing = pkg
			} else {
				appearanceNotice(c, look.Live)
			}
		})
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
	box := ui.Row().Style(style.Width(style.Fill), style.Height(ThemePreviewHeight), style.Background(t.Background), style.Align(style.Stretch)).PassThrough(true)
	art.BindPreview(box)
	if art != nil {
		box.Draw(func(pt *ui.Painter, r ui.Rect) { kit.PreviewPicture(pt, art, r) })
	}
	box.Children(func() {
		ui.Column().Style(style.Width(48), style.Padding(8), style.Gap(8), style.Background(t.Sidebar)).Children(func() {
			ui.Box().Style(style.Size(12, 12), style.Radius(6), style.Background(t.Primary))
			for range 3 {
				ui.Box().Style(style.Width(style.Fill), style.Height(4), style.Background(t.Foreground.Alpha(0.12)))
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(12), style.Gap(8)).Children(func() {
			ui.Box().Style(style.Width(64), style.MaxWidth(style.Percent(100)), style.Height(8), style.Radius(4), style.Background(t.Foreground.Alpha(0.3)))
			ui.Box().Style(style.Width(style.Fill), style.Height(4), style.Background(t.Foreground.Alpha(0.1)))
			ui.Spacer()
			ui.Row().Style(style.Height(24), style.Padding(4), style.Radius(t.Radius), style.Background(t.Surface)).Children(func() {
				ui.Spacer()
				ui.Box().Style(style.Size(16, 16), style.Radius(8), style.Background(t.Primary))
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
	w := func() float32 { return DialogWidth(c, 640) }
	kit.Dialog(c, bind(&d.open, d.refresh), func(panel ui.Element) {
		panel.Key("theme-details").Style(style.Width(w)).Label(title)
		ui.Dynamic(func() {
			kit.DialogHeader(c, title)
			kit.DialogBody(c).Key("body").Style(style.Shrink(1), style.MinHeight(0), style.Gap(16)).Children(func() {
				columns := func() style.TrackList {
					if w() < 520 {
						return style.Repeat(1, style.Fr(1))
					}
					return style.Repeat(2, style.Fr(1))
				}
				ui.Box().Key("previews").Style(style.Columns(columns), style.Gap(12), style.Width(style.Fill)).Children(func() {
					for _, dark := range []bool{false, true} {
						label := i18n.T(c, map[bool]string{false: "appearance_light", true: "appearance_dark"}[dark])
						ui.Column().Key(dark).Style(style.MinWidth(0), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Border), style.Overflow(style.Clip)).Children(func() {
							ThemeMiniature(c, pkg, dark)
							ui.Text(label).Style(style.FontSize(kit.RowFont), style.Padding(8, 12), style.TextColor(p.MutedForeground))
						})
					}
				})
				if pkg.Description != "" {
					ui.Text(pkg.Description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
				}
				kit.Group(c, "information", i18n.T(c, "appearance_information"), "", nil, func() {
					kit.Card(c, func() {
						info := func(key, label, value string) {
							kit.Row(c, key, label, "", func() {
								ui.Text(value).Style(style.FontSize(kit.RowFont)).Selectable().Style(style.TextAlign(style.End), style.MaxWidth(func() float32 { return max(0, w()-88) * 0.55 }), style.TextColor(p.MutedForeground))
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
					expanded := bind(&d.license)
					parts := ui.CollapsibleBase(expanded)
					parts.Trigger.Style(style.Width(style.Fill), style.MinHeight(48), style.Gap(12), style.Cursor(style.CursorPointer)).Children(func() {
						ui.Text(i18n.T(c, "settings_license")).Style(style.FontSize(kit.RowFont), style.TextColor(p.SurfaceForeground))
						ui.Spacer()
						if pkg.License.Name != "" {
							ui.Text(pkg.License.Name).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
						}
						ui.Icon(icons.ChevronDown).Style(style.FontSize(14), style.TextColor(p.MutedForeground), style.Rotate(func() float32 {
							if expanded.Get() {
								return 0
							}
							return -90
						}))
					})
					parts.Panel(func(ui.Element) {
						ui.Text(pkg.License.Text).Style(style.FontSize(kit.CaptionFont)).Selectable().Style(style.Padding(0, 0, 16, 0), style.TextColor(p.MutedForeground))
					})
				})
			})
			kit.DialogFooter(c, func() {
				kit.Secondary(c, i18n.T(c, "close")).Key("close").OnClick(func() { d.open = false; d.refresh() })
				if d.importing != nil {
					kit.PrimaryBusy(c, i18n.T(c, "plugins_install"), false, d.importing.Pending).Key("install").OnClick(func() {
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
					kit.Primary(c, label, false).Key("apply").Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) }).OnClick(func() { apply(pkg, look); d.refresh() })
				}
			})
		})
	})
}

// transparency is the container's and the window's opacity as sliders of
// transparency, 0 opaque to 100 at 45% opacity, their value after them.
func transparency(c *ui.Context, s *theme.Surfaces, changed func()) {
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
					ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
						value := ui.NewSignal(v)
						ui.Slider(value, 0, 100).Key("slider").Label(title).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).OnChange(func() { v := value.Peek(); *row.opacity = float32(1 - v*0.55/100); changed() })
						ui.Text(func() string { return fmt.Sprintf("%d%%", int(value.Get()+0.5)) }).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.Width(40), style.TextAlign(style.End), style.TextColor(p.SurfaceForeground))
					})
				})
			}
			// How much the columns blur a theme's window art, 0 to 100.
			title := i18n.T(c, "appearance_blur")
			kit.WideRow(c, "appearance_blur", title, "", func() {
				v := float64(s.Blur) * 100
				ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					value := ui.NewSignal(v)
					ui.Slider(value, 0, 100).Key("slider").Label(title).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).OnChange(func() { v := value.Peek(); s.Blur = float32(v / 100); changed() })
					ui.Text(func() string { return fmt.Sprintf("%d%%", int(value.Get()+0.5)) }).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.Width(40), style.TextAlign(style.End), style.TextColor(p.SurfaceForeground))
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
		grid := ui.Box().Key("scheme-grid").Style(style.Gap(gap), style.Width(style.Fill))
		// The sidebar and zoom can leave only a fraction of the window for settings.
		size := grid.Size()
		initial := *look.ColorScheme
		if look.Theme != nil && *look.Theme != "" {
			initial = ""
		}
		selectedID := ui.NewSignal(initial)
		grid.Style(style.Columns(func() style.TrackList {
			w := size.Get().Width
			cols := max(1, min(4, int((w+gap)/(minWidth+gap))))
			return style.Repeat(cols, style.Fr(1))
		})).Children(func() {
			for _, sc := range theme.ColorSchemes() {
				scheme := sc
				preview := theme.SchemeLook(scheme.ID, dark)
				label := i18n.T(c, scheme.LabelKey)
				selected := func() bool { return selectedID.Get() == scheme.ID }
				tile := ui.ButtonBase().Key("scheme-" + scheme.ID).Label(label).AccessSelected(selected)
				fill := p.Surface.Over(p.Background)
				ui.Watch(selected, func(_, _ bool) { tile.Repaint() })
				tile.Style(style.Width(style.Fill), style.MinWidth(0), style.Cursor(style.CursorPointer), style.Radius(p.RadiusLg), style.Overflow(style.Clip), style.Background(fill), style.Hover(style.Background(p.Hover.Over(fill))))
				// Paint the selection ring inside the tile to avoid changing its geometry.
				tile.DrawOver(func(pt *ui.Painter, r ui.Rect) {
					edge, weight := p.Foreground.Alpha(.075), float32(1)
					if selectedID.Peek() == scheme.ID {
						edge, weight = p.Primary, 2
					} else if tile.FocusVisible() {
						edge, weight = p.Ring, 2
					} else if pt.Hovered() {
						edge = p.Foreground.Alpha(.18)
					}
					pt.Border(r, edge, weight, p.RadiusLg)
				}).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).PassThrough(true).Children(func() {
						ui.Box().Key("mini").Style(style.Width(style.Fill), style.Height(96)).Draw(func(pt *ui.Painter, bounds ui.Rect) {
							drawSchemePreview(pt, bounds, preview)
						})
						ui.Row().Key("footer").Style(style.Width(style.Fill), style.MinHeight(42), style.Padding(8, 12), style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
							ui.Box().Style(style.Size(16, 16), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								ui.Show(selected, func() { ui.Icon(icons.CircleCheck).Style(style.FontSize(16), style.TextColor(p.Primary)) })
							})
						})
					})
				}).OnClick(func() {
					wasPackage := look.Theme != nil && *look.Theme != ""
					if look.Theme != nil {
						*look.Theme = ""
					}
					*look.ColorScheme = scheme.ID
					defer look.notify()
					selectedID.Set(scheme.ID)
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
		pt.Border(pane, p.Tokens.TextBase.Alpha(.06), .5, 7)
	}
	x, w := pane.X+9, pane.W-18
	pt.Fill(ui.Rect{X: x, Y: pane.Y + 11, W: w * 0.58, H: 5}, p.Foreground.Alpha(0.40), 3)
	pt.Fill(ui.Rect{X: x, Y: pane.Y + 21, W: w * 0.83, H: 4}, p.Foreground.Alpha(0.14), 2)
	input := ui.Rect{X: x, Y: pane.Y + pane.H - 27, W: w, H: 18}
	pt.Fill(input, p.Foreground.Alpha(0.055), 6)
	pt.Fill(ui.Rect{X: x + w - 13, Y: input.Y + 4.5, W: 9, H: 9}, p.Primary, 4.5)
}

func customBackground(c *ui.Context, look Look, m *Model) {
	if look.CustomBackground == nil {
		return
	}
	ui.Dynamic(func() { backgroundControls(c, look, m, theme.Of(c)) })
}

func backgroundControls(c *ui.Context, look Look, m *Model, p *theme.Palette) {
	bg := look.CustomBackground
	hasImage := bg.File != ""
	choose := func() {
		if a := m.AppearanceActions; a != nil && a.ChooseBackground != nil {
			a.ChooseBackground()
			m.Refresh()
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
			kit.Secondary(c, i18n.T(c, "appearance_background_clear")).Key("clear-bg").OnClick(func() {
				if a := m.AppearanceActions; a != nil && a.ClearBackground != nil {
					a.ClearBackground()
					m.Refresh()
					return
				}
				bg.File = ""
				m.Refresh()
			})
		}
		kit.Secondary(c, i18n.T(c, chooseKey)).Key("choose-bg").OnClick(choose)
	}, func() {
		if !hasImage {
			drop := ui.ButtonBase().Key("bg-empty").Label(i18n.T(c, "appearance_background_choose")).Style(style.Width(style.Fill), style.Height(88), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(kit.DashedBorder(p)), style.BorderStyle(style.Dashed), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Cursor(style.CursorPointer))
			drop.Style(style.Hover(style.Background(p.Hover)))
			drop.Children(func() {
				ui.Icon(icons.Image).Style(style.FontSize(18), style.TextColor(p.MutedForeground), style.Shrink(0))
				ui.Text(i18n.T(c, "appearance_background_empty")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}).OnClick(choose)
			return
		}
		kit.Card(c, func() {
			norm := bg.Normalized()
			bmp := theme.CustomBackgroundBitmap(norm.File)
			refreshPreview := look.notify
			kit.Bleed(c, "bg-banner", func() {
				if bmp != nil {
					dark := p.Dark
					preview := ui.Box().Key("bg-preview").Style(style.Margin(0, -16), style.Height(112), style.Background(p.Background), style.Overflow(style.Clip)).Draw(func(pt *ui.Painter, r ui.Rect) {
						norm := bg.Normalized()
						kit.PaintCover(pt, bmp, r, norm.Opacity)
						if dark && norm.AutoDim && norm.Dim > 0 {
							pt.Fill(r, style.Hex("#000000").Alpha(norm.Dim), 0)
						}
					})
					refreshPreview = func() { preview.Repaint(); look.notify() }
				} else {
					ui.Row().Key("bg-loading").Style(style.Margin(0, -16), style.Height(112), style.Background(p.Muted.Alpha(0.35)), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
						ui.Icon(icons.Image).Style(style.FontSize(20), style.TextColor(p.MutedForeground), style.Shrink(0))
					})
				}
			})
			kit.SwitchRow(c, "bg-auto-dim", i18n.T(c, "appearance_background_auto_dim"), i18n.T(c, "appearance_background_auto_dim_detail"), bind(&bg.AutoDim, func() { m.Refresh(); look.notify() }))
			if bg.AutoDim {
				dimTitle := i18n.T(c, "appearance_background_dim")
				kit.WideRow(c, "bg-dim", dimTitle, "", func() {
					v := float64(norm.Dim) * 100
					ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
						value := ui.NewSignal(v)
						ui.Slider(value, 0, 85).Key("slider").Label(dimTitle).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).OnChange(func() { v := value.Peek(); bg.Dim = float32(v / 100); refreshPreview() })
						ui.Text(func() string { return fmt.Sprintf("%d%%", int(value.Get()+0.5)) }).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.Width(40), style.TextAlign(style.End), style.TextColor(p.SurfaceForeground))
					})
				})
			}
			opTitle := i18n.T(c, "appearance_background_opacity")
			kit.WideRow(c, "bg-opacity", opTitle, "", func() {
				v := float64(norm.Opacity) * 100
				ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					value := ui.NewSignal(v)
					ui.Slider(value, 10, 100).Key("slider").Label(opTitle).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).OnChange(func() { v := value.Peek(); bg.Opacity = float32(v / 100); refreshPreview() })
					ui.Text(func() string { return fmt.Sprintf("%d%%", int(value.Get()+0.5)) }).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.Width(40), style.TextAlign(style.End), style.TextColor(p.SurfaceForeground))
				})
			})
		})
	})
}
