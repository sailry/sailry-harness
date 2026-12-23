package settings

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// permissions is each permission with its status, its system settings and the
// request, the check of them all, and the help for the grants made by adding
// the application to a list while one of them is missing. Asking the system and opening its settings are the system's,
// which the preview does not do.
func permissions(c *ui.Context, m *Model) {
	act := func(live func(*PermissionActions)) func() {
		return func() {
			if m.PermissionActions == nil {
				notice(c)
				return
			}
			live(m.PermissionActions)
		}
	}
	local := ObserveRows(m, func() []preview.Permission { return m.Permissions })
	busy := ObserveValue(m, func() bool { return m.Busy[BusyPermissions] })
	kit.GroupTitle(c, "permissions", func() string { return i18n.T(c, "permission_title") }, "", func() {
		ui.Dynamic(func() {
			if busy() {
				kit.BusyAction(c, i18n.T(c, "permission_check")).Key("check")
				return
			}
			kit.Action(c, icons.Reload, i18n.T(c, "permission_check"), false).Key("check").OnClick(act(func(a *PermissionActions) { a.Check() }))
		})
	}, func() {
		ui.Dynamic(func() {
			permissionSettingsRows(c, local(),
				func(resource string) { act(func(a *PermissionActions) { a.Request(resource) })() },
				func(resource string) { act(func(a *PermissionActions) { a.Settings(resource) })() })
		})
	})

	type hostState struct {
		shown, offline, readOnly, request, settings bool
		node                                        string
	}
	host := ObserveValue(m, func() hostState {
		a := m.PermissionActions
		if !m.Live || a == nil {
			return hostState{}
		}
		return hostState{true, a.HostUnavailable, a.HostReadOnly, a.HostRequest != nil, a.HostSettings != nil, m.ManagedNode}
	})
	remote := ObserveRows(m, func() []preview.Permission {
		if a := m.PermissionActions; m.Live && a != nil {
			return a.HostPermissions
		}
		return nil
	})
	ui.Dynamic(func() {
		state := host()
		if !state.shown {
			return
		}
		kit.Group(c, "host-permissions", i18n.T(c, "permission_host_title"), "", nil, func() {
			if state.offline {
				settingsTargetStatus(c, "connections_offline")
				return
			}
			rows := remote()
			if len(rows) == 0 {
				kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: i18n.T(c, "settings_empty"), Card: true})
				return
			}
			var request, open func(string)
			if !state.readOnly && state.request {
				request = func(resource string) {
					if a := m.PermissionActions; a != nil && a.HostRequest != nil {
						a.HostRequest(resource)
					}
				}
			}
			if !state.readOnly && state.settings {
				open = func(resource string) {
					if a := m.PermissionActions; a != nil && a.HostSettings != nil {
						a.HostSettings(resource)
					}
				}
			}
			permissionSettingsRows(c, rows, request, open)
		})
	})
	missing := func(x preview.Permission) bool {
		switch x.Resource {
		case "permission_full_disk", "permission_accessibility", "permission_screen":
		default:
			return false
		}
		return x.Status != "permission_granted" && x.Status != "permission_not_needed" && x.Status != "permission_remote" && x.Status != "permission_unavailable"
	}
	showHelp := ui.NewMemo(func() bool {
		return slices.ContainsFunc(local(), missing) || !host().readOnly && slices.ContainsFunc(remote(), missing)
	})
	ui.Dynamic(func() {
		if !showHelp.Get() {
			return
		}
		kit.Alert(c, "disk-help", kit.Info, i18n.T(c, "permission_disk_help"), func() {
			label := i18n.T(c, "permission_show_app")
			ghostIcon(c, icons.FolderOpen, label).OnClick(act(func(a *PermissionActions) { a.ShowApp() }))
		})
	})
	standingApprovalsSection(c, m)
}

func permissionSettingsRows(c *ui.Context, rows []preview.Permission, request, openSettings func(string)) {
	kit.Card(c, func() {
		for _, x := range rows {
			granted := x.Status == "permission_granted" || x.Status == "permission_not_needed"
			absent := x.Status == "permission_unavailable" || x.Status == "permission_remote"
			kit.Row(c, x.Resource, i18n.T(c, x.Resource), i18n.T(c, x.Status), func() {
				if granted && x.Settings && openSettings != nil {
					kit.Action(c, icons.Settings2, i18n.T(c, "permission_settings"), false).Key("settings").OnClick(func() { openSettings(x.Resource) })
				}
				if !granted && request != nil {
					action := "permission_request"
					if x.Settings {
						action = "permission_settings"
					}
					small(c, "request", i18n.T(c, action)).Disabled(absent).OnClick(func() { request(x.Resource) })
				}
			})
		}
	})
}

// PermissionActions are the live permissions page's actions. Check reads
// every grant; Request asks for a resource's missing grants or opens the
// system's settings when only they can change it; Settings opens the
// resource's page there; ShowApp reveals the application to add to a list.
type PermissionActions struct {
	Check           func()
	Request         func(resource string)
	Settings        func(resource string)
	ShowApp         func()
	HostPermissions []preview.Permission
	HostUnavailable bool
	HostReadOnly    bool
	HostRequest     func(resource string)
	HostSettings    func(resource string)
}

// ghostIcon is a small ghost button with an icon and a label.
func ghostIcon(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return kit.GhostLook(c, ui.ButtonBase().Key(label).Label(label), false).Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.Shrink(0)).Children(func() {
		ui.Icon(icon).Style(style.FontSize(14))
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
	})
}

// about shows the version, build and license, plus updates if configured or
// simulated in preview.
func about(c *ui.Context, m *Model) {
	p := theme.Of(c)
	text := func(s string) func() {
		return func() {
			ui.Text(s).Style(style.FontSize(kit.RowFont)).Selectable().Style(style.TextColor(p.MutedForeground))
		}
	}
	kit.Group(c, "app", cmp.Or(m.DisplayProductName(c.Locale()), i18n.T(c, "app")), "", nil, func() {
		kit.Card(c, func() {
			kit.Row(c, "version", i18n.T(c, "settings_version"), "", text(m.Version))
			kit.Row(c, "build", i18n.T(c, "settings_build"), "", text(i18n.T(c, cmp.Or(m.Build, "preview"))))
			kit.Row(c, "license", i18n.T(c, "settings_license"), "", text("Apache-2.0"))
			if website, display, ok := safeWebsiteURL(m.Website); ok {
				kit.Row(c, "website", i18n.T(c, "menu_website"), "", func() {
					btn := ui.ButtonBase().Key("open-website").Label(display).Style(style.Cursor(style.CursorPointer), style.Align(style.Center), style.Gap(6), style.Padding(4, 6), style.Radius(p.Radius))
					btn.Style(style.TextColor(p.MutedForeground), style.Hover(style.Background(p.Hover), style.TextColor(p.Foreground)))
					btn.OnClick(func() { c.OpenURL(website) }).Children(func() {
						ui.Text(display).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
						ui.Icon(icons.ExternalLink).Style(style.FontSize(13), style.Shrink(0))
					})
				})
			}
		})
	})
	if !m.Live || m.UpdateActions != nil {
		updates(c, m)
	}
}

func safeWebsiteURL(raw string) (string, string, bool) {
	website := strings.TrimSpace(raw)
	if website == "" {
		return "", "", false
	}
	u, err := url.Parse(website)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", false
	}
	display := u.Host + strings.TrimRight(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		display += "?" + u.RawQuery
	}
	return website, display, true
}
