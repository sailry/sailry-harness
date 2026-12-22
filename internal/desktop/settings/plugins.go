package settings

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// The Plugins page (settings/plugins*, plugins/*): the inventory's
// controls (check updates, update all, review updates, download,
// install), the installed plugins classified as plugins as resource
// cards, and the dialogs: configuration, install, download from Git,
// the updates review with release notes, and uninstall.

var pluginSettingsMessages = Messages{"plugins_settings_title", "plugins_failed", "plugins_settings_conflict", "plugins_unknown"}

// Update reports whether the Node offers an actionable package update.
func Update(p *preview.Package) bool { return p.UpdateAvailable && !p.Pinned }

// Classified are the installed packages of a kind.
func Classified(ps []preview.Package, kind preview.PackageKind) []int {
	var out []int
	for i := range ps {
		if ps[i].Kind == kind && ps[i].Installed {
			out = append(out, i)
		}
	}
	return out
}

// pluginConfig is the plugin's settings drafted, with the secret action (0
// keep, 1 replace, 2 clear) of each secret.
type pluginConfig struct {
	open       bool
	pending    bool
	generation uint64
	id         string
	// name is the package's, given by the live runtime that opened the
	// dialog: a Desktop package configured while another host is selected
	// is not in that host's list.
	name    string
	node    string
	save    func([]viewmodel.Setting, map[string]int, func(bool))
	fields  []preview.Setting
	secrets map[string]int
	tabs    []viewmodel.SettingsTab
	tab     int
}

// pluginDownload is the Git repository, revision and path, and the download's
// progress while pending.
type pluginDownload struct {
	open                  bool
	repository, rev, path string
	pending               bool
	generation            uint64
	started               time.Time
}

// pluginInstall is a package path and directory.
type pluginInstall struct {
	open           bool
	pending        bool
	generation     uint64
	pkg, directory string
}

// pluginUpdates is the candidates chosen.
type pluginUpdates struct {
	open   bool
	chosen map[string]bool
}

func (m *Model) pkg(id string) *preview.Package {
	for _, list := range [][]preview.Package{m.Packages, m.MarketPlugins} {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
	}
	return nil
}

// compatibility is the Node's reason this package cannot run.
func compatibility(c *ui.Context, p *preview.Package) string {
	if p.Unsupported != "" {
		return i18n.T(c, "plugins_version_unsupported", "reason", p.Unsupported)
	}
	if p.Requires == "" {
		return ""
	}
	return i18n.T(c, "plugins_requires_sailry", "version", p.Requires)
}

// tints are the declared tile colors in theme.Tints' order.
var tints = []string{"blue", "violet", "teal", "amber", "gray"}

// ownIcons are the icons declared as SVG markup, parsed once; nil for
// markup in error.
var ownIcons sync.Map

// IconTile is a record's icon on a size DIPs square tile, radius 11 at 36.
// A glyph (a Phosphor or Reicon name, or the record's own SVG) is white,
// 5/9 of the tile, on the gradient of the declared tint, or of the tint the
// name hashes to. A brand mark ("ailogo:<slug>") of one color is drawn in
// one ink on the gradient of that color, so a dark mark stays legible on a
// dark page. Another brand, and a name asking for a variant
// ("ailogo:<slug>-color"), is drawn on a neutral tile, in the brand's
// colors where the collection has them and in the foreground color
// otherwise. fallback is the glyph of a record declaring
// no icon and of a name nothing draws.
func IconTile(c *ui.Context, name, icon, tint string, fallback *ui.SVG, size float32) {
	tile := ui.Row().Style(style.Size(size), style.Shrink(0), style.Radius(size*11/36), style.Align(style.Center), style.Justify(style.Center))
	if top, bottom, ink, branded := icons.PluginTint(icon); branded {
		if mark, err := icons.Plugin(icon); err == nil {
			tile.Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.FillGradient(r, ui.LinearGradient{From: top, To: bottom, Angle: 180}, size*11/36)
			}).Style(style.TextColor(ink)).Children(func() {
				ui.Icon(mark).Style(style.FontSize(size * 5 / 9))
			})
			return
		}
	}
	if mark, colored := icons.PluginBrand(icon); mark != nil {
		pal := theme.Of(c)
		tile.Style(style.Background(pal.Hover), style.BorderWidth(1), style.BorderColor(pal.Border), style.TextColor(pal.Foreground)).Children(func() {
			if colored {
				ui.Image(mark).Style(style.Size(size * 11 / 18))
			} else {
				ui.Icon(mark).Style(style.FontSize(size * 11 / 18))
			}
		})
		return
	}
	glyph := fallback
	if strings.HasPrefix(icon, "<") {
		parsed, known := ownIcons.Load(icon)
		if !known {
			svg, _ := ui.ParseSVG([]byte(icon))
			parsed, _ = ownIcons.LoadOrStore(icon, svg)
		}
		if svg := parsed.(*ui.SVG); svg != nil {
			glyph = svg
		}
	} else if svg, err := icons.Plugin(icon); err == nil {
		glyph = svg
	}
	accent := kit.Tint(name)
	if i := slices.Index(tints, tint); i >= 0 {
		accent = theme.Tints[i]
	}
	tile.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.FillGradient(r, ui.LinearGradient{From: accent[0], To: accent[1], Angle: 180}, size*11/36)
	}).Style(style.TextColor(theme.OnTint)).Children(func() {
		ui.Icon(glyph).Style(style.FontSize(size * 5 / 9))
	})
}

func plugins(c *ui.Context, s *State) {
	m := s.Model
	type target struct {
		node    string
		offline bool
	}
	host := ui.NewMemo(func() target { m.observe(); return target{m.managedNodeID(), m.packageTargetOffline()} })
	ui.Dynamic(func() {
		if host.Get().offline {
			settingsTargetStatus(c, "connections_offline")
			return
		}
		t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
		type toolbarState struct {
			filter                             EnabledFilter
			empty, checking, checked, updating bool
			updates                            int
		}
		toolbar := ui.NewMemo(func() toolbarState {
			m.observe()
			state := toolbarState{filter: m.pluginFilter, empty: true, checking: m.Busy[BusyPluginUpdates], checked: m.checked}
			for _, i := range Classified(m.Packages, preview.KindPlugin) {
				state.empty = false
				if Update(&m.Packages[i]) {
					state.updates++
				}
				if m.checked && m.Busy[BusyPackage+m.Packages[i].ID] {
					state.updating = true
				}
			}
			return state
		})
		body := ui.Column().Key("installed").Style(style.Width(style.Fill), style.Gap(16))
		body.Children(func() {
			ui.Dynamic(func() {
				state := toolbar.Get()
				updates := state.updates
				CatalogToolbar(c, func() {
					m.pluginFilter.Tabs(c, t("plugins_installed"), m.Refresh)
				}, func() {
					kit.SecondaryBusy(c, t("plugins_check_updates"), state.checking).Key("check").Disabled(state.empty || state.checking).OnClick(func() {
						if m.PackageActions != nil && m.PackageActions.CheckUpdates != nil {
							m.PackageActions.CheckUpdates(preview.KindPlugin)
							return
						}
						m.checked = true
						m.Refresh()
						switch {
						case updates == 0:
							kit.Toast(c, kit.Done, t("plugins_up_to_date"))
						default:
							kit.Toast(c, kit.Done, t("plugins_updates_found", "count", updates))
						}
					})
					if state.checked && updates > 0 {
						kit.SecondaryBusy(c, t("plugins_update_all"), state.updating).Key("update-all").OnClick(func() {
							if m.PackageActions != nil && m.PackageActions.Update != nil {
								var names []string
								for _, index := range Classified(m.Packages, preview.KindPlugin) {
									if p := m.Packages[index]; Update(&p) {
										names = append(names, p.ID)
									}
								}
								m.PackageActions.Update(names)
								return
							}
							notice(c)
						})
					}
					if state.checked && updates > 0 {
						kit.Secondary(c, t("plugins_review_updates")).Key("review").OnClick(func() {
							m.updates = pluginUpdates{open: true, chosen: map[string]bool{}}
							m.Refresh()
						})
					}
					kit.Secondary(c, t("plugins_download")).Key("download").OnClick(func() {
						m.download = pluginDownload{open: true, generation: m.download.generation + 1}
						m.Refresh()
					})
					kit.Primary(c, t("plugins_install"), false).Key("install").Children(func() { ui.Text(t("plugins_install")).Style(style.FontSize(kit.RowFont)) }).
						OnClick(func() { m.install = pluginInstall{open: true, generation: m.install.generation + 1}; m.Refresh() })
				})
			})
			// Keep adjacent switches and menus mounted when another package
			// changes, even if the controller replaces the whole catalog.
			cards := ui.NewMemoFunc(func() []pluginTile {
				m.observe()
				var rows []pluginTile
				for i := range m.Packages {
					p := &m.Packages[i]
					if !p.Installed || p.Kind != preview.KindPlugin || !m.pluginFilter.Matches(p.Enabled) {
						continue
					}
					description := p.Description
					if msg := compatibility(c, p); msg != "" && Update(p) {
						description = msg
					}
					rows = append(rows, pluginTile{id: p.ID, name: p.Name, description: description, version: p.Version, icon: p.Icon, tint: p.Tint, enabled: p.Enabled, update: Update(p), busy: m.Busy[BusyPackage+p.ID]})
				}
				return rows
			}, slices.Equal)
			ui.Show(func() bool { return len(cards.Get()) == 0 }, func() {
				kit.Result(c, kit.ResultProps{Icon: icons.Puzzle, Title: t("plugins_empty"), Card: true})
			}, func() {
				kit.ResponsiveCatalogGrid(c, body, func() {
					ui.For(cards.Get, func(p pluginTile) string { return p.id }, func(p pluginTile) {
						ui.Dynamic(func() { pluginCard(c, s, p) })
					})
				})
			})
		})
	})
	PackageConfigurationDialog(c, m)
	type dialogState struct {
		open, pending bool
		generation    uint64
	}
	ui.DynamicOn(func() dialogState {
		m.observe()
		e := m.install
		return dialogState{e.open, e.pending, e.generation}
	}, func(dialogState) { pluginInstallDialog(c, m) })
	ui.DynamicOn(func() dialogState {
		m.observe()
		e := m.download
		return dialogState{e.open, e.pending, e.generation}
	}, func(dialogState) { pluginDownloadDialog(c, m) })
	ui.Show(ObserveValue(m, func() bool { return m.updates.open }), func() { pluginUpdatesDialog(c, m) })
	ui.DynamicOn(func() string { m.observe(); return m.uninstalling }, func(string) {
		t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
		if p := m.pkg(m.uninstalling); p != nil {
			open := true
			Confirm(c, "uninstall", &open, t("plugins_uninstall"), t("plugins_remove_effect", "name", p.Name), t("plugins_uninstall"), func(yes bool) {
				defer m.Refresh()
				m.uninstalling = ""
				if !yes {
					return
				}
				if m.PackageActions != nil && m.PackageActions.Uninstall != nil {
					id := p.ID
					details := s.Details
					m.PackageActions.Uninstall(id, func(ok bool) {
						if ok && details != nil && s.Details == details && details.ID == id {
							s.Details = nil
						}
					})
					m.uninstalling = ""
					return
				}
				p.Installed, p.Enabled = false, false
				if s.Details != nil && s.Details.ID == p.ID {
					s.Details = nil
				}
				kit.Toast(c, kit.Done, t("plugins_uninstalled"))
			})
		}
	})
}

type pluginTile struct {
	id, name, description, version, icon, tint string
	enabled, update, busy                      bool
}

// pluginCard is the plugin's card opening its details, its update, switch and
// menu (information, configure, update, uninstall).
func pluginCard(c *ui.Context, s *State, p pluginTile) {
	m := s.Model
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	busy := p.busy
	kit.CatalogResource(c, p.id, p.name, p.description, p.version, func() { IconTile(c, p.name, p.icon, p.tint, icons.Puzzle, kit.TileSize) }, func() { s.ShowDetails(DetailPlugin, p.id) }, func() {
		if busy {
			// Its update, switch or removal runs: the spinner, and no press.
			kit.BusyAction(c, p.name).Key("busy")
		} else if p.update {
			kit.Action(c, icons.Download, t("plugins_update_available"), false).Key("update").OnClick(func() {
				if m.PackageActions != nil && m.PackageActions.Update != nil {
					m.PackageActions.Update([]string{p.id})
					return
				}
				notice(c)
			})
		}
		enabled := ui.NewSignal(p.enabled)
		ui.Switch(enabled, "").Key("enabled").Label(t("plugins_enabled") + " " + p.name).Disabled(busy).OnChange(func() {
			current := m.pkg(p.id)
			if current == nil || !current.Installed {
				return
			}
			current.Enabled = enabled.Peek()
			defer m.Refresh()
			if m.PackageActions != nil && m.PackageActions.Toggle != nil {
				m.PackageActions.Toggle(p.id, current.Enabled)
			}
		})
		kit.MenuButton(c, "plugin-menu-"+p.id, func(b ui.Element) {
			kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
		}, func(menu *kit.Menu) {
			p := m.pkg(p.id)
			if p == nil || !p.Installed {
				return
			}
			if menu.Item(t("plugins_information")).Icon(icons.Info).Chosen() {
				s.ShowDetails(DetailPlugin, p.ID)
			}
			if len(p.Settings) > 0 && menu.Item(t("plugins_configure")).Icon(icons.Settings2).Chosen() {
				m.openConfig(p)
				m.Refresh()
			}
			if menu.Item(t("market_update")).Icon(icons.Download).Disabled(busy || !Update(p)).Chosen() {
				if m.PackageActions != nil && m.PackageActions.Update != nil {
					m.PackageActions.Update([]string{p.ID})
				} else {
					notice(c)
				}
			}
			// The menu no longer pins a version; a plugin pinned before keeps
			// its way back to following updates.
			if p.Official && p.Installed && p.Pinned && menu.Item(t("plugins_resume_following")).Disabled(busy).Chosen() {
				if m.PackageActions != nil && m.PackageActions.PinPlugin != nil {
					m.PackageActions.PinPlugin(p.ID, false)
				} else {
					p.Pinned = false
				}
			}
			menu.Separator()
			if menu.Item(t("plugins_uninstall")).Icon(icons.Trash).Danger().Disabled(busy).Chosen() {
				m.uninstalling = p.ID
				m.Refresh()
			}
		}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd}).Key("menu")
	})
}

func (m *Model) openConfig(p *preview.Package) {
	if m.PackageActions != nil && m.PackageActions.Configure != nil {
		m.PackageActions.Configure(p.ID)
		return
	}
	m.config = pluginConfig{open: true, generation: m.config.generation + 1, id: p.ID, fields: slices.Clone(p.Settings), secrets: map[string]int{}}
}

// Check validates the configuration draft: the i18n key of the problem, or
// "".
func (e *pluginConfig) Check() string {
	for _, f := range e.fields {
		switch {
		case f.Kind == "secret" && e.secrets[f.Name] == 1 && f.Value == "":
			return "plugins_settings_secret_required"
		case f.Kind == "secret" && f.Required && (e.secrets[f.Name] == 2 || !f.Set && f.Value == ""):
			return "plugins_settings_required"
		case f.Kind == "number" && f.Value != "":
			if _, err := strconv.ParseFloat(f.Value, 64); err != nil {
				return "plugins_settings_number"
			}
		case f.Required && f.Kind != "secret" && strings.TrimSpace(f.Value) == "" && !(f.Kind == "choice" && slices.Contains(f.Options, f.Value)):
			return "plugins_settings_required"
		}
	}
	return ""
}

// PackageConfigurationDialog is one field per setting; a saved secret keeps,
// replaces or clears its value. The Plugins and Connectors pages draw it;
// elsewhere, as a package's own page whose header opens its settings, the
// live runtime's dialog hook does.
func PackageConfigurationDialog(c *ui.Context, m *Model) {
	// Keep native text editors, IME and focus alive across unrelated host updates.
	// Only the dialog identity, edit lock and field visibility change its shape.
	type formKey struct {
		generation    uint64
		open, pending bool
		tab           int
		visibility    string
	}
	ui.DynamicOn(func() formKey {
		m.observe()
		e := &m.config
		var visibility strings.Builder
		for _, f := range e.fields {
			switch f.Kind {
			case "bool":
				visibility.WriteString(strconv.FormatBool(f.Value == "true"))
			case "secret":
				visibility.WriteByte(byte(e.secrets[f.Name]))
			}
		}
		return formKey{e.generation, e.open, e.pending, e.tab, visibility.String()}
	}, func(formKey) {
		e := &m.config
		p := m.pkg(e.id)
		if !e.open || p == nil && e.name == "" {
			return
		}
		name := e.name
		if name == "" {
			name = p.Name
		}
		t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
		title := t("plugins_settings_title")
		kit.Dialog(c, bind(&e.open, m.Refresh), func(panel ui.Element) {
			panel.Key("plugin-config").Style(style.Width(func() float32 { return min(560, width(c)-48) })).Label(title)
			kit.DialogHeader(c, title)
			if len(e.tabs) > 0 {
				titles := make([]string, len(e.tabs))
				for i, tab := range e.tabs {
					titles[i] = tab.Title
				}
				e.tab = min(max(e.tab, 0), len(e.tabs)-1)
				kit.Segmented(c, "tabs", bind(&e.tab, m.Refresh), titles, kit.SegmentedProps{Block: true}).Disabled(e.pending)
			}
			kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(16)).Children(func() {
				if len(e.fields) == 0 {
					ui.Text(t("plugins_settings_none")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				}
				// A required setting is checked on Save, as a toast names it,
				// not marked under every field.
				for _, i := range e.visible() {
					f := &e.fields[i]
					if PluginEffortShown(e.fields, *f) {
						continue
					}
					label := f.Title
					kit.Field(c, f.Name, label, "", func() {
						switch f.Kind {
						case "bool":
							on := f.Value == "true"
							value := ui.NewSignal(on)
							ui.Switch(value, "").Key("switch").Label(label).Disabled(e.pending).OnChange(func() { f.Value = strconv.FormatBool(value.Peek()); m.Refresh() })
						case "choice":
							chosen := slices.Index(f.Options, f.Value)
							Pick(c, "select", label, &chosen, f.Options, e.pending).Style(style.Width(style.Fill)).OnChange(func() {
								f.Value = f.Options[chosen]
							})
						case "model":
							PluginModelField(c, e.fields, f, m.modelOptions(e.node), label, e.pending)
						case "secret":
							action := e.secrets[f.Name]
							if f.Set {
								kit.Segmented(c, "action", bind(&action, func() { e.secrets[f.Name] = action; m.Refresh() }), []string{t("plugins_settings_keep"), t("plugins_settings_replace"), t("plugins_settings_clear")}, kit.SegmentedProps{Block: true}).Label(label).Disabled(e.pending)
							}
							switch {
							case !f.Set || action == 1:
								textInput(&f.Value).Password(true).Key("input").Label(label).Placeholder(t("plugins_settings_input_hint", "field", label)).Style(style.Width(style.Fill)).Disabled(e.pending)
							case action == 0:
								ui.Text(t("plugins_settings_configured")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
							default:
								ui.Text(t("plugins_settings_clear_effect")).Style(style.FontSize(kit.CaptionFont), style.TextColor(func() style.Color { return theme.Of(c).Warning }))
							}
						default:
							textInput(&f.Value).Key("input").Label(label).Placeholder(t("plugins_settings_input_hint", "field", label)).Style(style.Width(style.Fill)).Disabled(e.pending)
						}
					})
				}
			})
			DialogFooter(c, t("settings_save"), func() { m.ClosePackageConfiguration(); m.Refresh() }, func() {
				defer m.Refresh()
				if !e.open || e.pending {
					return
				}
				if problem := e.Check(); problem != "" {
					kit.Toast(c, kit.Failed, t(problem))
					return
				}
				if e.save != nil {
					e.pending = true
					id, generation := e.id, e.generation
					e.save(slices.Clone(e.fields), e.secrets, func(ok bool) {
						if e.id == id && e.generation == generation {
							defer m.Refresh()
							e.pending = false
							if ok {
								m.ClosePackageConfiguration()
							}
						}
					})
					return
				}
				if p == nil {
					return
				}
				saved := Stored[[]preview.Setting]{Saved: p.Settings, Draft: e.fields}
				for i := range saved.Draft {
					f := &saved.Draft[i]
					if f.Kind == "secret" {
						f.Set = e.secrets[f.Name] != 2 && (f.Set || f.Value != "")
						f.Value = "" // secrets are never kept
					}
				}
				o := saved.Commit()
				p.Settings = saved.Saved
				report(c, o, Messages{Failed: pluginSettingsMessages.Failed, Conflict: pluginSettingsMessages.Conflict, Uncertain: pluginSettingsMessages.Uncertain})
				e.open = false
			}, e.pending)
		})
	})
}

// pluginInstallDialog is a package path and a working directory; the preview
// installs nothing.
func pluginInstallDialog(c *ui.Context, m *Model) {
	e := &m.install
	if m.PackageActions != nil && m.PackageActions.Install != nil {
		if !e.open {
			return
		}
		title := i18n.T(c, "plugins_install")
		kit.Dialog(c, bind(&e.open, m.Refresh), func(panel ui.Element) {
			panel.Key("plugin-install").Style(style.Width(func() float32 { return min(520, width(c)-48) })).Label(title)
			kit.DialogHeader(c, title)
			for _, field := range []struct {
				label, hint string
				value       *string
			}{{"plugins_package", "form_package_hint", &e.pkg}, {"plugins_directory", "form_directory_hint", &e.directory}} {
				kit.Field(c, field.label, i18n.T(c, field.label), "", func() {
					value := bind(field.value)
					input := func() ui.Element {
						return ui.TextInput(value).Key("input").Label(i18n.T(c, field.label)).Placeholder(i18n.T(c, field.hint)).Disabled(e.pending)
					}
					if field.value != &e.pkg || m.PackageActions.Browse == nil {
						input().Style(style.Width(style.Fill))
						return
					}
					// The package is read on this machine before its upload,
					// so its picker browses this machine whichever host is
					// shown.
					ui.Row().Key("row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						input().Style(style.Grow(1), style.MinWidth(0))
						generation := e.generation
						kit.IconButton(c, icons.FolderOpen, i18n.T(c, "files_open"), 32, false).Key("browse").Disabled(e.pending).OnClick(func() {
							m.PackageActions.Browse(i18n.T(c, "local_host_name"), strings.TrimSpace(e.directory),
								func() bool { return e.open && !e.pending && e.generation == generation },
								func(path string) { value.Set(path) })
						})
					})
				})
			}
			DialogFooter(c, title, func() { e.open = false; m.Refresh() }, func() {
				defer m.Refresh()
				if e.pending {
					return
				}
				if strings.TrimSpace(e.pkg) == "" {
					kit.Toast(c, kit.Failed, i18n.T(c, "plugins_package_required"))
					return
				}
				e.pending = true
				generation := e.generation
				m.PackageActions.Install(e.pkg, e.directory, func(ok bool) {
					// The dialog opened since is another install's.
					if e.generation != generation {
						return
					}
					defer m.Refresh()
					e.pending = false
					if ok {
						e.open = false
					}
				})
			}, e.pending)
		})
		return
	}
	DraftDialog(c, "plugin-install", &e.open, "plugins_install", []DraftField{
		{Label: "plugins_package", Hint: "form_package_hint", Value: &e.pkg},
		{Label: "plugins_directory", Hint: "form_directory_hint", Value: &e.directory},
	}, func() string {
		if strings.TrimSpace(e.pkg) == "" {
			return "plugins_package_required"
		}
		notice(c)
		return ""
	})
}

// pluginDownloadDialog is a Git repository, a revision and a path, then
// Install, Installing with its progress, or Retry.
func pluginDownloadDialog(c *ui.Context, m *Model) {
	e := &m.download
	if !e.open {
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("plugins_download")
	kit.Dialog(c, bind(&e.open, m.Refresh), func(panel ui.Element) {
		panel.Key("plugin-download").Style(style.Width(func() float32 { return min(520, width(c)-48) })).Label(title)
		kit.DialogHeader(c, title)
		for _, f := range []struct {
			label, hint string
			value       *string
		}{{"skills_repository", "skills_repository_hint", &e.repository}, {"skills_revision", "skills_revision_hint", &e.rev}, {"plugins_path", "plugins_path_hint", &e.path}} {
			kit.Field(c, f.label, t(f.label), "", func() {
				textInput(f.value).Key("input").Label(t(f.label)).Placeholder(t(f.hint)).Style(style.Width(style.Fill)).Disabled(e.pending)
			})
		}
		if e.pending {
			if m.PackageActions != nil {
				ui.Column().Key("progress").Style(style.Gap(6)).Children(func() {
					ui.ProgressBar(-1).Style(style.Width(style.Fill), style.Height(4))
					ui.Text(t("plugins_preparing_package")).Style(style.FontSize(kit.CaptionFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				})
			} else {
				// The preview's download: progress over two seconds, then the
				// notice that nothing was fetched.
				fraction := ui.NewSignal(0.0)
				var cancel func()
				var advance func()
				advance = func() {
					progress := float64(c.Now().Sub(e.started)) / float64(2*time.Second)
					if progress >= 1 {
						e.pending, e.open = false, false
						notice(c)
						m.Refresh()
						return
					}
					fraction.Set(progress)
					cancel = c.After(time.Second/kit.FPS, advance)
				}
				cancel = c.After(time.Second/kit.FPS, advance)
				ui.OnCleanup(func() { cancel() })
				ui.Column().Key("progress").Style(style.Gap(6)).Children(func() {
					ui.ProgressBar(fraction.Get).Style(style.Width(style.Fill), style.Height(4))
					ui.Text(t("plugins_preparing_package")).Style(style.FontSize(kit.CaptionFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				})
			}
		}
		label := t("plugins_install")
		if e.pending {
			label = t("plugins_installing")
		}
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("settings_cancel")).Key("cancel").OnClick(func() {
				if m.PackageActions != nil && m.PackageActions.CancelDownload != nil {
					m.PackageActions.CancelDownload()
				}
				e.open, e.pending = false, false
				m.Refresh()
			})
			kit.Primary(c, label, e.pending).Key("ok").Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) }).OnClick(func() {
				if !strings.HasPrefix(e.repository, "https://") {
					kit.Toast(c, kit.Failed, t("skills_invalid"))
					return
				}
				defer m.Refresh()
				e.pending, e.started = true, c.Now()
				if m.PackageActions != nil && m.PackageActions.Download != nil {
					generation := e.generation
					m.PackageActions.Download(e.repository, e.rev, e.path, func(ok bool) {
						if e.generation != generation {
							return
						}
						defer m.Refresh()
						e.pending = false
						if ok {
							e.open = false
						}
					})
				}
			})
		})
	})
}

// pluginUpdatesDialog is each candidate with its version, what it needs and
// its release notes, chosen by a check; Update (n) and Later.
func pluginUpdatesDialog(c *ui.Context, m *Model) {
	e := &m.updates
	if !e.open {
		return
	}
	// Snapshot only the data rendered in the review. Selection belongs to
	// each checkbox and the footer count, not the dialog or release notes.
	type updateRow struct {
		ID, Name, Icon, Tint, Latest, Notes string
		Permissions                         []string
	}
	rows := func() []updateRow {
		m.observe()
		var entries []updateRow
		for i := range m.Packages {
			p := &m.Packages[i]
			if p.Installed && Update(p) {
				entries = append(entries, updateRow{p.ID, p.Name, p.Icon, p.Tint, p.Latest, p.Notes, slices.Clone(p.AddedPermissions)})
			}
		}
		return entries
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("plugins_updates_title")
	kit.Dialog(c, bind(&e.open, m.Refresh), func(panel ui.Element) {
		panel.Key("plugin-updates").Style(style.Width(func() float32 { return min(560, width(c)-48) })).Label(title)
		kit.DialogHeader(c, title)
		kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(12)).Children(func() {
			ui.For(rows, func(p updateRow) string { return p.ID }, func(p updateRow) {
				ui.Dynamic(func() {
					pal := theme.Of(c)
					ui.Column().Key(p.ID).Style(style.Gap(6), style.Padding(12), style.BorderWidth(1), style.BorderColor(pal.Border), style.Radius(pal.RadiusLg)).Children(func() {
						ui.Row().Style(style.Gap(12)).Children(func() {
							on := e.chosen[p.ID]
							chosen := ui.NewSignal(on)
							ui.Checkbox(chosen, "").Key("check").Label(p.Name).OnChange(func() { e.chosen[p.ID] = chosen.Peek(); m.Refresh() })
							IconTile(c, p.Name, p.Icon, p.Tint, icons.Puzzle, 28)
							ui.Column().Style(style.Grow(1), style.Gap(kit.TitleGap)).Children(func() {
								ui.Text(p.Name).Style(style.FontSize(kit.RowFont))
								ui.Text(t("plugins_update_version", "version", p.Latest)).Style(style.FontSize(kit.CaptionFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
							})
						})
						releaseNotes(c, p.Notes)
						addedPermissions(c, &preview.Package{AddedPermissions: p.Permissions})
					})
				})
			})
		})
		count := ObserveValue(m, func() int {
			n := 0
			for i := range m.Packages {
				if p := &m.Packages[i]; Update(p) && e.chosen[p.ID] {
					n++
				}
			}
			return n
		})
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("plugins_updates_later")).Key("later").OnClick(func() { e.open = false; m.Refresh() })
			ui.Dynamic(func() {
				n := count()
				label := t("plugins_updates_selected", "count", n)
				kit.Primary(c, label, n == 0).Key("ok").Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) }).OnClick(func() {
					e.open = false
					defer m.Refresh()
					if m.PackageActions != nil && m.PackageActions.Update != nil {
						var names []string
						for i := range m.Packages {
							if p := &m.Packages[i]; Update(p) && e.chosen[p.ID] {
								names = append(names, p.ID)
							}
						}
						m.PackageActions.Update(names)
						return
					}
					notice(c)
				})
			})
		})
	})
}

// addedPermissions names what an update asks that the installed version
// does not have.
func addedPermissions(c *ui.Context, p *preview.Package) {
	if len(p.AddedPermissions) == 0 {
		return
	}
	warning := func() style.Color { return theme.Of(c).Warning }
	ui.Row().Key("added-permissions").Style(style.Gap(8), style.Padding(8, 12), style.Align(style.Start)).Children(func() {
		ui.Icon(icons.Shield).Style(style.FontSize(16), style.Shrink(0), style.TextColor(warning))
		ui.Text(i18n.T(c, "market_details_added_permissions")+": "+strings.Join(labels(c, p.AddedPermissions), ", ")).Style(style.FontSize(kit.RowFont), style.Grow(1), style.Shrink(1), style.TextColor(warning))
	})
}

// releaseNotes is the notes' lines as plain text, list markers dropped.
func releaseNotes(c *ui.Context, notes string) {
	if strings.TrimSpace(notes) == "" {
		return
	}
	ui.Column().Key("notes").Style(style.Gap(8), style.Padding(8, 12)).Children(func() {
		for i, line := range strings.Split(notes, "\n") {
			line = strings.TrimPrefix(strings.TrimSpace(line), "- ")
			if line != "" {
				ui.Text(line).Key(i).Style(style.FontSize(kit.RowFont)).Selectable()
			}
		}
	})
}

// visible are the indexes of the fields the chosen tab shows, as the
// reference's configuration tabs: its fields in its order, only its Enabled
// field while that is off, then the fields no tab holds. Without tabs, all.
func (e *pluginConfig) visible() []int {
	index := func(name string) int {
		return slices.IndexFunc(e.fields, func(f preview.Setting) bool { return f.Name == name })
	}
	if len(e.tabs) == 0 {
		out := make([]int, len(e.fields))
		for i := range out {
			out[i] = i
		}
		return out
	}
	tab := e.tabs[min(max(e.tab, 0), len(e.tabs)-1)]
	on := tab.Enabled == "" || index(tab.Enabled) >= 0 && e.fields[index(tab.Enabled)].Value == "true"
	var out []int
	for _, name := range tab.Fields {
		if i := index(name); i >= 0 && (on || name == tab.Enabled) {
			out = append(out, i)
		}
	}
	for i, f := range e.fields {
		if !slices.ContainsFunc(e.tabs, func(tab viewmodel.SettingsTab) bool { return slices.Contains(tab.Fields, f.Name) }) {
			out = append(out, i)
		}
	}
	return out
}

// PluginEffortShown reports whether f is an effort a model field of fields
// chooses in its own picker: the form draws no field of its own for it.
func PluginEffortShown(fields []preview.Setting, f preview.Setting) bool {
	return f.Kind == "effort" && slices.ContainsFunc(fields, func(model preview.Setting) bool {
		return model.Kind == "model" && model.Name == f.Model
	})
}

// PluginModelField is a package's model setting: kit.ModelSelect of the
// models it offers, by their names. Where an effort setting follows the
// field, the picker offers each model's efforts after Follow model, the
// effort "", and choosing writes both, so the form has no effort row.
// PluginEffortShown tells the forms which fields it draws this way.
func PluginModelField(c *ui.Context, fields []preview.Setting, f *preview.Setting, known []kit.ModelOption, label string, disabled bool) {
	models := kit.ModelsOffered(known, f.Options)
	var effort *preview.Setting
	for i := range fields {
		if fields[i].Kind == "effort" && fields[i].Model == f.Name {
			effort = &fields[i]
		}
	}
	props := kit.ModelSelectProps{Placement: "plugin-settings", Label: label, Placeholder: i18n.T(c, "composer_select_model"), Models: models,
		Model: f.Value, Disabled: disabled, OnChange: func(id, _ string) { f.Value = id }}
	if effort != nil {
		// A level the chosen model does not take, as the schemas' "none",
		// follows the model: resolveModel would reject it.
		if !slices.Contains(effort.Efforts[f.Value], effort.Value) {
			effort.Value = ""
		}
		for i := range models {
			models[i].Efforts = effort.Efforts[models[i].ID]
		}
		props.Effort, props.AutoEffort = effort.Value, i18n.T(c, "plugins_settings_follow_model")
		props.OnChange = func(id, level string) { f.Value, effort.Value = id, level }
	}
	choice := ui.NewSignal([2]string{props.Model, props.Effort})
	save := props.OnChange
	props.OnChange = func(id, level string) { save(id, level); choice.Set([2]string{id, level}) }
	kit.ModelSelectBound(c, func() kit.ModelSelectProps { v := choice.Get(); o := props; o.Model, o.Effort = v[0], v[1]; return o }).Key("select").Style(style.Width(style.Fill))
}
