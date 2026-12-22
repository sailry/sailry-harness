package desktop

import (
	"github.com/egoist/mygo/style"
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
	ui.Dynamic(func() {
		settings.Title(c, s)
		kit.Group(c, "executors", i18n.T(c, "connections_hosts"), "", func() {
			m.CheckHostsButton(c)
			kit.Secondary(c, i18n.T(c, "connections_share_executor")).Key("join").OnClick(func() { s.JoinExecutor(); s.Refresh() })
			label := i18n.T(c, "connections_add_executor")
			kit.Primary(c, label, false).Key("add").Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) }).OnClick(func() { s.AddHost(); s.Refresh() })
		}, func() { devices(c, m, true) })
		kit.Group(c, "phones", i18n.T(c, "connections_mobile"), "", func() {
			kit.Secondary(c, i18n.T(c, "connections_connect_phone")).Key("connect-phone").OnClick(func() { s.ConnectPhone(); s.Refresh() })
		}, func() { devices(c, m, false) })
	})
	ui.Dynamic(func() {
		settings.Title(c, s)
		addHost(c, m)
		joinExecutor(c, m)
		connectPhone(c, m)
		connectionDialogs(c, m)
		pr := m.ConnectionForm()
		pr.Rename.Dialog(c, m.ConnectionActions)
		if d := pr.Revoking; d != nil {
			settings.Confirm(c, "revoke", new(true), i18n.T(c, "live_revoke")+" "+deviceName(c, *d), i18n.T(c, "connections_revoke_confirm"), i18n.T(c, "live_revoke"), func(ok bool) {
				if pr.Revoking != d {
					return
				}
				pr.Revoking = nil
				defer m.Refresh()
				if ok {
					if m.ConnectionActions != nil && m.ConnectionActions.Revoke != nil {
						m.ConnectionActions.Revoke(*d)
					} else {
						kit.Message(c, i18n.T(c, "preview_notice"))
					}
				}
			})
		}
	})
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
	inspect, rename := i18n.T(c, "workspace_host"), i18n.T(c, "workspace_rename")
	copyID, revoke := i18n.T(c, "connections_copy_id"), i18n.T(c, "live_revoke")
	kit.Card(c, func() {
		for _, d := range list {
			canRename := execution && m.ConnectionActions != nil && m.ConnectionActions.RenameHost != nil && !form.Status.Revoking[d.ID]
			row := ui.Row().Key(d.ID).Style(style.Padding(12, 0), style.Gap(12))
			row.ContextMenu(func(menu *ui.Menu) {
				if execution && m.ConnectionActions != nil && m.ConnectionActions.Inspect != nil {
					menu.Item(inspect).OnClick(func() { m.ConnectionActions.Inspect(d) })
				}
				if canRename {
					menu.Item(rename).OnClick(func() { form.Rename.Open(d.ID, d.Name); m.Refresh() })
				}
				menu.Item(copyID).OnClick(func() { c.Clipboard().SetText(d.ID) })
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
					ui.Icon(platformIcon(d)).Style(style.FontSize(20), style.TextColor(p.Foreground))
				}, badge)
				ui.Row().Style(style.Shrink(0), style.Gap(12)).Children(func() {
					if d.Online && !d.Local && d.RTT > 0 {
						// The size of the status beside it.
						ui.Textf("%d ms", d.RTT).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					}
					// CrychicUI's status look, its dot in the success color for
					// a device that is reachable and muted for one that is
					// not, with the label at the rows' 14 (CrychicUI's own
					// text is fixed at 0.85rem).
					text := i18n.T(c, deviceStatus(d))
					tint := func() style.Color {
						if d.Online {
							return theme.Of(c).Success
						}
						return theme.Of(c).MutedForeground
					}
					dot := func() float32 { return c.Theme().Space(2) }
					ui.Row().Key("status").Style(style.Shrink(0), style.AlignSelf(style.Center), style.Align(style.Center), style.Gap(dot)).Role(ui.RoleStatus).Label(text).Style(style.TextColor(p.MutedForeground)).Children(func() {
						ui.Box().Style(style.Size(dot), style.Radius(999), style.Background(tint))
						ui.Text(text).Style(style.FontSize(kit.RowFont))
					})
					if execution {
						m.HostUpdateButton(c, d)
					}
					ui.Row().Style(style.Width(28), style.Justify(style.End)).Children(func() {
						// A pairing being removed cannot be removed again.
						if form.Status.Revoking[d.ID] {
							ui.Row().Key("revoking").Style(style.Size(28, 28), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								kit.Busy(c).Label(revoke)
							})
							return
						}
						kit.MenuButton(c, "device-menu-"+d.ID, func(b ui.Element) {
							kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
						}, func(menu *kit.Menu) {
							if execution && m.ConnectionActions != nil && m.ConnectionActions.Inspect != nil && menu.Item(inspect).Chosen() {
								m.ConnectionActions.Inspect(d)
							}
							if canRename && menu.Item(rename).Chosen() {
								form.Rename.Open(d.ID, d.Name)
								m.Refresh()
							}
							if menu.Item(revoke).Danger().Chosen() {
								form.Revoking = &d
								m.Refresh()
							}
						}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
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

// draft mirrors control edits into the owning settings draft for this mount.
func draft[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(next, _ T) {
		if next == *field {
			return
		}
		*field = next
		for _, notify := range changed {
			notify()
		}
	})
	return value
}
