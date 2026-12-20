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
	ui.Dynamic(func() { settings.Title(c, s); renderRows(c, s) })
}

func renderRows(c *ui.Context, s *settings.State) {
	b := &s.Browser
	act := s.BrowserActions
	t := func(key string) string { return i18n.T(c, key) }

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
					if s.Live && act != nil && act.SetPersistent != nil {
						act.SetPersistent(b.Persistent)
					}
				})
			})
		})
	})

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
					if s.Live && act != nil && act.SaveExternal != nil {
						act.SaveExternal()
					} else {
						b.ExternalEnabled.Commit()
					}
				})
			})
			if act != nil && act.PrepareExtension != nil && !s.DemoMode {
				kit.Row(c, "extension", t("browser_extension_title"), t("browser_extension_hint"), func() {
					if act.OpenEdgeStore != nil {
						kit.IconButton(c, edgeIcon, t("browser_edge_store"), 32, false).Key("edge").OnClick(act.OpenEdgeStore)
					}
					kit.IconButton(c, icons.FolderOpen, t("browser_extension_action"), 32, false).Key("prepare").OnClick(act.PrepareExtension)
				})
			}
		})
	})

	open := ui.NewSignal(len(b.Profiles) > 0)
	title := t("browser_choose_profile")
	kit.Dialog(c, open, func(dialog ui.Element) {
		dialog.Key("browser-profiles-dialog").Style(style.Width(func() float32 { return settings.DialogWidth(c, 388+2*kit.DialogInset) })).Label(title)
		kit.DialogHeader(c, title)
		ui.ScrollView().Key("profiles").Style(style.Width(style.Fill), style.MaxHeight(320), style.Gap(4)).Children(func() {
			for _, profile := range b.Profiles {
				profile := profile
				busy := b.Importing && b.ImportingProfile == profile.ID
				disabled := !b.Enabled || (b.Importing && !busy)
				kit.TextActionBusy(c, profile.Name, disabled, busy).Key(profile.ID).Style(style.Width(style.Fill), style.Justify(style.Start)).
					OnClick(func() {
						if s.Live && act != nil && act.ImportChrome != nil {
							act.ImportChrome(profile.ID)
						}
					})
			}
		})
	})
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown || len(b.Profiles) == 0 || b.Importing {
			return
		}
		defer s.Refresh()
		if act != nil && act.CloseProfiles != nil {
			act.CloseProfiles()
		} else {
			b.Profiles = nil
		}
	})
}
