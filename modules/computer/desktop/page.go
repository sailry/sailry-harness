package desktop

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Computer,
		Group:   "settings_group_tools",
		Icon:    icons.Monitor,
		Order:   900,
		Render:  render,
	}
}

func render(c *ui.Context, s *settings.State) {
	m := &s.Computer

	t := func(key string) string { return i18n.T(c, key) }

	status := settings.ObserveValue(s.Model, func() string { return m.Status })
	ui.Dynamic(func() {
		if status() != "" {
			kit.Result(c, kit.ResultProps{Title: t(m.Status), Card: true})
			return
		}

		type switchState struct{ loaded, available, pending, enabled bool }
		enabled := settings.ObserveValue(s.Model, func() switchState { return switchState{m.Loaded, m.Available, m.Enabled.Pending, m.Enabled.Draft} })
		ui.Dynamic(func() {
			enabled()
			kit.Group(c, "computer_settings", t("computer_settings"), "", nil, func() {
				kit.Card(c, func() {
					desc := t("computer_enabled_description")
					if m.Loaded && !m.Available {
						desc = t("computer_helper_unavailable")
					}
					disabled := !m.Loaded || m.Enabled.Pending || (!m.Available && !m.Enabled.Draft)
					kit.Row(c, "enabled", t("computer_enabled"), desc, func() {
						value := ui.NewSignal(m.Enabled.Draft)
						ui.Switch(value, "").Key("switch").Label(t("computer_enabled")).Disabled(disabled).OnChange(func() {
							defer s.Refresh()
							m.Enabled.Draft = value.Peek()
							if act := s.ComputerActions; s.Live && act != nil && act.Save != nil {
								act.Save()
							} else {
								m.Enabled.Commit()
							}
						})
					})
				})
			})
		})
		saved := settings.ObserveValue(s.Model, func() bool { return m.Enabled.Saved })
		ui.Show(saved, func() {
			rows := settings.ObserveRows(s.Model, func() []preview.Permission { return m.Permissions })
			type permissionState struct{ loaded, checking, readOnly, request, open bool }
			actions := settings.ObserveValue(s.Model, func() permissionState {
				a := s.ComputerActions
				return permissionState{m.Loaded, m.Checking, m.HostReadOnly, a != nil && a.RequestPermission != nil, a != nil && a.OpenSettings != nil}
			})
			ui.Dynamic(func() {
				available := actions()
				rows()

				kit.Group(c, "computer_permissions", t("computer_permissions_section"), "", func() {
					if m.Checking {
						kit.BusyAction(c, t("computer_permissions_refresh")).Key("check")
						return
					}
					kit.Action(c, icons.Reload, t("computer_permissions_refresh"), !m.Loaded).Key("check").OnClick(func() {
						if act := s.ComputerActions; s.Live && act != nil && act.CheckPermissions != nil {
							act.CheckPermissions()
						} else {
							kit.Message(c, t("preview_notice"))
						}
					})
				}, func() {
					if len(m.Permissions) == 0 {
						kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: t("settings_empty"), Card: true})
						return
					}
					kit.Card(c, func() {
						for _, perm := range m.Permissions {
							perm := perm
							granted := perm.Status == "permission_granted" || perm.Status == "permission_not_needed"
							absent := perm.Status == "permission_unavailable" || perm.Status == "permission_remote"
							kit.Row(c, perm.Resource, t(perm.Resource), t(perm.Status), func() {
								if m.HostReadOnly {
									return
								}
								if granted && perm.Settings && available.open {
									kit.Action(c, icons.Settings2, t("permission_settings"), false).Key("settings").OnClick(func() {
										if act := s.ComputerActions; act != nil && act.OpenSettings != nil {
											act.OpenSettings(perm.Resource)
										}
									})
								}
								if !granted && available.request {
									actionKey := "permission_request"
									if perm.Settings {
										actionKey = "permission_settings"
									}
									kit.Secondary(c, t(actionKey)).Key("request").Style(style.Height(28)).Disabled(absent || m.Checking).OnClick(func() {
										act := s.ComputerActions
										if act == nil {
											return
										}
										if perm.Settings && act.OpenSettings != nil {
											act.OpenSettings(perm.Resource)
										} else if act.RequestPermission != nil {
											act.RequestPermission(perm.Resource)
										}
									})
								}
							})
						}
					})
					if m.HostReadOnly {
						kit.Alert(c, "remote-help", kit.Info, t("computer_permissions_remote"), nil)
					} else if slices.ContainsFunc(m.Permissions, func(x preview.Permission) bool {
						return x.Status != "permission_granted" && x.Status != "permission_not_needed" && x.Status != "permission_remote" && x.Status != "permission_unavailable"
					}) {
						kit.Alert(c, "disk-help", kit.Info, t("permission_disk_help"), func() {
							label := t("permission_show_app")
							kit.GhostLook(c, ui.ButtonBase().Key("show-app").Label(label), false).Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.Shrink(0)).Children(func() {
								ui.Icon(icons.FolderOpen).Style(style.FontSize(14))
								ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
							}).OnClick(func() {
								if act := s.ComputerActions; act != nil && act.ShowApp != nil {
									act.ShowApp()
								}
							})
						})
					}
				})
			})
		})
	})
}
