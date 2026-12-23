package desktop

import (
	_ "embed"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// Microsoft Edge mark from Simple Icons 11.15.0 (CC0).
//
//go:embed edge.svg
var edgeSVG []byte

var edgeIcon = ui.MustParseSVG(edgeSVG)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Browser,
		Group:   "settings_group_tools",
		Icon:    icons.Web,
		Order:   800,
		Render:  render,
	}
}

func render(c *ui.Context, s *settings.State) {
	b := &s.Browser

	t := func(key string) string { return i18n.T(c, key) }

	type localState struct{ supported, persistence, enabled, persistent, importing, scanning bool }
	local := settings.ObserveValue(s.Model, func() localState {
		return localState{b.Supported, b.PersistenceSupported, b.Enabled, b.Persistent, b.Importing, b.Importing && len(b.Profiles) == 0}
	})
	ui.Dynamic(func() {
		local()
		kit.Group(c, "browser_data", t("browser_data"), "", nil, func() {
			if !b.Supported && !b.PersistenceSupported {
				kit.Result(c, kit.ResultProps{Title: t("browser_import_unavailable"), Card: true})
				return
			}
			kit.Card(c, func() {
				scanning := b.Importing && len(b.Profiles) == 0
				if b.Supported {
					kit.Row(c, "chrome_import", t("browser_chrome_import"), t("browser_chrome_description"), func() {
						kit.SecondaryBusy(c, t("browser_import"), scanning).Key("scan").
							Disabled(!b.Enabled || b.Importing).
							OnClick(func() {
								act := s.BrowserActions
								if !s.Live || act == nil || act.ScanChrome == nil {
									kit.Message(c, t("preview_notice"))
									return
								}
								act.ScanChrome()
							})
					})
				}
				description := "browser_data_description"
				if !b.Supported {
					description = "browser_windows_site_data"
				}
				kit.Row(c, "persistent", t("browser_data_local"), t(description), func() {
					value := ui.NewSignal(b.Persistent)
					ui.Switch(value, "").Key("switch").Label(t("browser_data_local")).Disabled(!b.Enabled || b.Importing).OnChange(func() {
						defer s.Refresh()
						b.Persistent = value.Peek()
						if act := s.BrowserActions; s.Live && act != nil && act.SetPersistent != nil {
							act.SetPersistent(b.Persistent)
						}
					})
				})
			})
		})
	})
	type externalState struct {
		status                                               string
		loaded, available, pending, enabled, extension, edge bool
	}
	external := settings.ObserveValue(s.Model, func() externalState {
		act := s.BrowserActions
		extension := act != nil && act.PrepareExtension != nil && !s.DemoMode
		return externalState{b.ExternalStatus, b.ExternalLoaded, b.ExternalAvailable, b.ExternalEnabled.Pending, b.ExternalEnabled.Draft, extension, extension && act.OpenEdgeStore != nil}
	})
	ui.Dynamic(func() {
		controls := external()
		kit.Group(c, "browser_external", t("browser_external_section"), "", nil, func() {
			if b.ExternalStatus != "" {
				kit.Result(c, kit.ResultProps{Title: t(b.ExternalStatus), Card: true})
				return
			}
			kit.Card(c, func() {
				desc := t("browser_external_description")
				if b.ExternalLoaded && !b.ExternalAvailable {
					desc = t("browser_external_unavailable")
				}
				disabled := !b.ExternalLoaded || b.ExternalEnabled.Pending || (!b.ExternalAvailable && !b.ExternalEnabled.Draft)
				kit.Row(c, "external_enabled", t("browser_external_enabled"), desc, func() {
					value := ui.NewSignal(b.ExternalEnabled.Draft)
					ui.Switch(value, "").Key("switch").Label(t("browser_external_enabled")).Disabled(disabled).OnChange(func() {
						defer s.Refresh()
						b.ExternalEnabled.Draft = value.Peek()
						if act := s.BrowserActions; s.Live && act != nil && act.SaveExternal != nil {
							act.SaveExternal()
						} else {
							b.ExternalEnabled.Commit()
						}
					})
				})
				if controls.extension {
					kit.Row(c, "extension", t("browser_extension_title"), t("browser_extension_hint"), func() {
						if controls.edge {
							kit.IconButton(c, edgeIcon, t("browser_edge_store"), 32, false).Key("edge").OnClick(func() {
								if act := s.BrowserActions; act != nil && act.OpenEdgeStore != nil {
									act.OpenEdgeStore()
								}
							})
						}
						kit.IconButton(c, icons.FolderOpen, t("browser_extension_action"), 32, false).Key("prepare").OnClick(func() {
							if act := s.BrowserActions; act != nil && act.PrepareExtension != nil {
								act.PrepareExtension()
							}
						})
					})
				}
			})
		})
	})
	profiles := settings.ObserveRows(s.Model, func() []settings.BrowserProfile { return b.Profiles })
	type importState struct {
		enabled, importing bool
		profile            string
	}
	progress := settings.ObserveValue(s.Model, func() importState { return importState{b.Enabled, b.Importing, b.ImportingProfile} })
	ui.Show(func() bool { return len(profiles()) != 0 }, func() {
		open := ui.NewSignal(true)
		title := func() string { return t("browser_choose_profile") }
		content := func() {
			state := progress()
			kit.DialogHeader(c, title())
			ui.ScrollView().Key("profiles").Style(style.Width(style.Fill), style.MaxHeight(320), style.Gap(4)).Children(func() {
				for _, profile := range profiles() {
					profile := profile
					busy := state.importing && state.profile == profile.ID
					disabled := !state.enabled || (state.importing && !busy)
					kit.TextActionBusy(c, profile.Name, disabled, busy).Key(profile.ID).Style(style.Width(style.Fill), style.Justify(style.Start)).
						OnClick(func() {
							if act := s.BrowserActions; s.Live && act != nil && act.ImportChrome != nil {
								act.ImportChrome(profile.ID)
							}
						})
				}
			})
		}
		kit.Dialog(c, open, func(dialog ui.Element) {
			dialog.Key("browser-profiles-dialog").Style(style.Width(func() float32 { return settings.DialogWidth(c, 388+2*kit.DialogInset) })).Label(title)
			ui.Dynamic(content)
		})
		ui.Watch(open.Get, func(shown, _ bool) {
			if shown || len(b.Profiles) == 0 {
				return
			}
			if b.Importing {
				open.Set(true)
				return
			}
			defer s.Refresh()
			if act := s.BrowserActions; act != nil && act.CloseProfiles != nil {
				act.CloseProfiles()
			} else {
				b.Profiles = nil
			}
		})
	})
}
