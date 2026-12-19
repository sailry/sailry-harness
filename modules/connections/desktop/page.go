//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Connections,
		Group:   "settings_group_tools",
		Icon:    icons.Network,
		Order:   200,
		Render:  render,
	}
}

func render(c *ui.Context, s *settings.State) {
	m := s.Model
	pr := m.ConnectionForm()
	kit.Group(c, "executors", i18n.T(c, "connections_hosts"), "", func() {
		m.CheckHostsButton(c)
		kit.Secondary(c.Key("join"), i18n.T(c, "connections_share_executor")).OnClick(s.JoinExecutor)
		label := i18n.T(c, "connections_add_executor")
		kit.Primary(c.Key("add"), label, false).Children(func() { ui.Text(c, label).FontSize(kit.RowFont) }).OnClick(s.AddHost)
	}, func() { devices(c, m, true) })
	kit.Group(c, "phones", i18n.T(c, "connections_mobile"), "", func() {
		kit.Secondary(c.Key("connect-phone"), i18n.T(c, "connections_connect_phone")).OnClick(s.ConnectPhone)
	}, func() { devices(c, m, false) })
	addHost(c, m)
	joinExecutor(c, m)
	connectPhone(c, m)
	connectionDialogs(c, m)
	pr.Rename.Dialog(c, m.ConnectionActions)
	if d := pr.Revoking; d != nil {
		open := true
		// Removing the pairing tells the device to forget this one.
		if kit.AlertDialog(c.Key("revoke"), &open, i18n.T(c, "live_revoke")+" "+deviceName(c, *d),
			i18n.T(c, "connections_revoke_confirm"), i18n.T(c, "settings_cancel"), i18n.T(c, "live_revoke")) == 1 {
			if m.ConnectionActions != nil && m.ConnectionActions.Revoke != nil {
				m.ConnectionActions.Revoke(*d)
			} else {
				kit.Message(c, i18n.T(c, "preview_notice"))
			}
		}
		if !open {
			pr.Revoking = nil
		}
	}
}

// devices lists the hosts (execution) or the mobile controllers: each a media
// row of its platform, name and short ID, then its latency, its status dot
// and label, and revoking its pairing.
func devices(c *ui.Context, m *settings.Model, execution bool) {
	form := m.ConnectionForm()
	p := theme.Of(c)
	var list []viewmodel.Device
	counts := viewmodel.HostNameCounts{}
	for _, d := range m.Devices {
		if !d.Local && !d.Controller && d.Execution == execution {
			list = append(list, d)
			if execution {
				counts[d.Name]++
			}
		}
	}
	if len(list) == 0 {
		kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: i18n.T(c, "settings_empty"), Card: true})
		return
	}
	kit.Card(c, func() {
		for _, d := range list {
			canRename := execution && m.ConnectionActions != nil && m.ConnectionActions.RenameHost != nil && !form.Status.Revoking[d.ID]
			row := ui.Row(c.Key(d.ID)).Padding(12, 0).Gap(12)
			row.ContextMenu(func(menu *ui.Menu) {
				if execution && m.ConnectionActions != nil && m.ConnectionActions.Inspect != nil && menu.Item(i18n.T(c, "workspace_host")).Chosen() {
					m.ConnectionActions.Inspect(d)
				}
				if canRename && menu.Item(i18n.T(c, "workspace_rename")).Chosen() {
					form.Rename.Open(d.ID, d.Name)
				}
				if menu.Item(i18n.T(c, "connections_copy_id")).Chosen() {
					c.WriteClipboard(d.ID)
				}
			})
			row.Children(func() {
				system, release := deviceFacts(d, i18n.T(c, "app"))
				if execution {
					release = m.HostUpdateVersion(c, d)
				}
				var badge func()
				if release != "" {
					badge = func() { kit.Tags(c, release) }
				}
				if execution {
					system = syncSummary(c, d)
				}
				kit.MediaRow(c, counts.Label(deviceName(c, d), d.ID), system, func() {
					ui.Icon(c, platformIcon(d)).FontSize(20).TextColor(p.Foreground)
				}, badge)
				ui.Row(c).Shrink(0).Gap(12).Children(func() {
					if d.Online && !d.Local && d.RTT > 0 {
						// The size of the status beside it.
						ui.Textf(c, "%d ms", d.RTT).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					}
					// CrychicUI's status look, its dot in the success color for
					// a device that is reachable and muted for one that is
					// not, with the label at the rows' 14 (CrychicUI's own
					// text is fixed at 0.85rem).
					text, tint := i18n.T(c, deviceStatus(d)), c.Theme().TextMuted
					if d.Online {
						tint = c.Theme().Success
					}
					ui.Row(c.Key("status")).Shrink(0).AlignSelf(ui.Center).AlignItems(ui.Center).Gap(c.Theme().Space(2)).
						Role(ui.RoleStatus).Label(text).TextColor(p.MutedForeground).Children(func() {
						ui.Box(c).Size(c.Theme().Space(2), c.Theme().Space(2)).Radius(999).Background(tint)
						ui.Text(c, text).FontSize(kit.RowFont)
					})
					if execution {
						m.HostUpdateButton(c, d)
					}
					ui.Row(c).Width(28).Justify(ui.End).Children(func() {
						// A pairing being removed cannot be removed again.
						if form.Status.Revoking[d.ID] {
							ui.Row(c.Key("revoking")).Size(28, 28).Center().Children(func() {
								kit.Busy(c).Label(i18n.T(c, "live_revoke"))
							})
							return
						}
						kit.MenuButton(c.Key("menu"), "device-menu-"+d.ID, func(b ui.Element) {
							kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
						}, func(menu *kit.Menu) {
							if execution && m.ConnectionActions != nil && m.ConnectionActions.Inspect != nil && menu.Item(i18n.T(c, "workspace_host")).Chosen() {
								m.ConnectionActions.Inspect(d)
							}
							if canRename && menu.Item(i18n.T(c, "workspace_rename")).Chosen() {
								form.Rename.Open(d.ID, d.Name)
							}
							if menu.Item(i18n.T(c, "live_revoke")).Danger().Chosen() {
								form.Revoking = &d
							}
						}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
					})
				})
			})
		}
	})
}

func syncSummary(c *ui.Context, d viewmodel.Device) string {
	var status string
	switch d.SyncStatus {
	case "failed":
		status = i18n.T(c, "connections_sync_failed", "reason", d.SyncError)
	case "syncing":
		status = i18n.T(c, "connections_syncing")
	case "synced":
		status = i18n.T(c, "connections_synced")
	default:
		return i18n.T(c, "connections_sync_pending")
	}
	return status + " · " + i18n.T(c, "connections_cached_plugins", "count", d.CachedPlugins)
}

func deviceName(c *ui.Context, d viewmodel.Device) string {
	if d.Name != "" {
		return d.Name
	}
	return i18n.T(c, "connections_device", "id", deviceShortID(d.ID))
}

// deviceShortID is the start of a Node ID, enough to tell devices apart.
func deviceShortID(id string) string { return id[:min(8, len(id))] }

// deviceFacts is what a device reported of itself: its system with the
// version when known, and its Sailry release; either may be "".
func deviceFacts(d viewmodel.Device, app string) (string, string) {
	system := map[string]string{"macos": "macOS", "windows": "Windows", "linux": "Linux", "ios": "iOS", "android": "Android"}[d.Platform]
	if system != "" && d.OS != "" {
		system += " " + d.OS
	}
	if d.Version == "" {
		return system, ""
	}
	return system, app + " " + d.Version
}

// deviceStatus is the status label's key: the route of an online remote
// device, else this computer, online or offline (label_key).
func deviceStatus(d viewmodel.Device) string {
	switch {
	case d.Online && !d.Local && d.Route == "p2p":
		return "connection_route_p2p"
	case d.Online && !d.Local && d.Route == "relay":
		return "connection_route_relay"
	case d.Local:
		return "composer_host_local"
	case d.Online:
		return "connections_online"
	}
	return "connections_offline"
}

func platformIcon(d viewmodel.Device) *ui.SVG {
	icon := icons.Platform(d.Platform)
	if icon == icons.Device && !d.Execution {
		return icons.Smartphone
	}
	return icon
}
