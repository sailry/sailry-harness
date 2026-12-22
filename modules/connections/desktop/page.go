package desktop

import (
	"maps"
	"slices"
	"strconv"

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
	all := settings.ObserveRows(m, func() []viewmodel.Device { return m.Devices })
	ui.Dynamic(func() {
		kit.Group(c, "executors", i18n.T(c, "connections_hosts"), "", func() {
			m.CheckHostsButton(c)
			kit.Secondary(c, i18n.T(c, "connections_share_executor")).Key("join").OnClick(func() { s.JoinExecutor(); s.Refresh() })
			label := i18n.T(c, "connections_add_executor")
			kit.Primary(c, label, false).Key("add").Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) }).OnClick(func() { s.AddHost(); s.Refresh() })
		}, func() { devices(c, m, all, true) })
		kit.Group(c, "phones", i18n.T(c, "connections_mobile"), "", func() {
			kit.Secondary(c, i18n.T(c, "connections_connect_phone")).Key("connect-phone").OnClick(func() { s.ConnectPhone(); s.Refresh() })
		}, func() { devices(c, m, all, false) })
	})
	pr := m.ConnectionForm()
	type pairing struct {
		generation       uint64
		add, join, phone bool
	}
	active := settings.ObserveValue(m, func() pairing { return pairing{m.ConnectionGeneration(), pr.AddOpen, pr.JoinOpen, pr.PhoneOpen} })
	ui.Dynamic(func() {
		active()
		addHost(c, m)
		joinExecutor(c, m)
		connectPhone(c, m)
	})
	connectionDialogs(c, m)
	m.HostRenameDialog(c)
	revoking := settings.ObserveValue(m, func() *viewmodel.Device { return pr.Revoking })
	ui.Dynamic(func() {
		if d := revoking(); d != nil {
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
func devices(c *ui.Context, m *settings.Model, all func() []viewmodel.Device, execution bool) {
	list := ui.NewMemoFunc(func() []viewmodel.Device {
		var rows []viewmodel.Device
		for _, d := range all() {
			if !d.Local && !d.Controller && d.Execution == execution {
				rows = append(rows, d)
			}
		}
		return rows
	}, slices.Equal[[]viewmodel.Device])
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		counts := ui.NewMemoFunc(func() viewmodel.HostNameCounts {
			names := viewmodel.HostNameCounts{}
			if execution {
				for _, d := range list.Get() {
					names[d.Name]++
				}
			}
			return names
		}, maps.Equal[viewmodel.HostNameCounts])
		kit.Card(c, func() {
			ui.ForStore(list, func(d viewmodel.Device) string { return d.ID }, func(item *ui.Store[viewmodel.Device]) {
				ui.Dynamic(func() { deviceRow(c, m, item, counts) })
			})
		})
	}, func() {
		ui.Dynamic(func() {
			kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: i18n.T(c, "settings_empty"), Card: true})
		})
	})
}

func deviceRow(c *ui.Context, m *settings.Model, item *ui.Store[viewmodel.Device], counts *ui.Memo[viewmodel.HostNameCounts]) {
	form := m.ConnectionForm()
	id, execution := item.Peek().ID, item.Peek().Execution
	canRename := func() bool {
		return execution && m.ConnectionActions != nil && m.ConnectionActions.RenameHost != nil && !form.Status.Revoking[id]
	}
	inspect, rename := i18n.T(c, "workspace_host"), i18n.T(c, "workspace_rename")
	copyID, revoke := i18n.T(c, "connections_copy_id"), i18n.T(c, "live_revoke")
	row := ui.Row().Key(id).Style(style.Padding(12, 0), style.Gap(12))
	row.ContextMenu(func(menu *ui.Menu) {
		if execution && m.ConnectionActions != nil && m.ConnectionActions.Inspect != nil {
			menu.Item(inspect).OnClick(func() {
				if a := m.ConnectionActions; a != nil && a.Inspect != nil {
					a.Inspect(item.Peek())
				}
			})
		}
		if canRename() {
			menu.Item(rename).OnClick(func() { form.Rename.Open(id, item.Peek().Name); m.Refresh() })
		}
		menu.Item(copyID).OnClick(func() { c.Clipboard().SetText(id) })
	})
	row.Children(func() {
		type summary struct{ title, system, release, platform string }
		meta := settings.ObserveValue(m, func() summary {
			d := item.Get()
			system, release := deviceFacts(d, i18n.T(c, "app"))
			if execution {
				release = m.HostUpdateVersion(c, d)
				system = syncSummary(c, d)
			}
			return summary{counts.Get().Label(deviceName(c, d), id), system, release, d.Platform}
		})
		ui.Dynamic(func() {
			v := meta()
			var badge func()
			if v.release != "" {
				badge = func() { kit.Tags(c, v.release) }
			}
			kit.MediaRow(c, v.title, v.system, func() {
				ui.Icon(platformIcon(item.Peek())).Style(style.FontSize(20), style.TextColor(theme.Of(c).Foreground))
			}, badge)
		})
		ui.Row().Style(style.Shrink(0), style.Gap(12)).Children(func() {
			latency := ui.NewMemo(func() int {
				if d := item.Get(); d.Online {
					return d.RTT
				}
				return 0
			})
			ui.Show(func() bool { return latency.Get() > 0 }, func() {
				ui.Text(func() string { return strconv.Itoa(latency.Get()) + " ms" }).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
			})
			text := func() string { return i18n.T(c, deviceStatus(item.Get())) }
			tint := func() style.Color {
				if item.Get().Online {
					return theme.Of(c).Success
				}
				return theme.Of(c).MutedForeground
			}
			dot := func() float32 { return c.Theme().Space(2) }
			ui.Row().Key("status").Style(style.Shrink(0), style.AlignSelf(style.Center), style.Align(style.Center), style.Gap(dot)).Role(ui.RoleStatus).Label(text).Style(style.TextColor(func() style.Color { return theme.Of(c).MutedForeground })).Children(func() {
				ui.Box().Style(style.Size(dot), style.Radius(999), style.Background(tint))
				ui.Text(text).Style(style.FontSize(kit.RowFont))
			})
			if execution {
				m.HostUpdateButton(c, item.Peek())
			}
			ui.Row().Style(style.Width(28), style.Justify(style.End)).Children(func() {
				revoking := settings.ObserveValue(m, func() bool { return form.Status.Revoking[id] })
				ui.Dynamic(func() {
					if revoking() {
						ui.Row().Key("revoking").Style(style.Size(28, 28), style.Align(style.Center), style.Justify(style.Center)).Children(func() { kit.Busy(c).Label(revoke) })
						return
					}
					kit.MenuButton(c, "device-menu-"+id, func(b ui.Element) {
						kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
					}, func(menu *kit.Menu) {
						d := item.Peek()
						if execution && m.ConnectionActions != nil && m.ConnectionActions.Inspect != nil && menu.Item(inspect).Chosen() {
							m.ConnectionActions.Inspect(d)
						}
						if canRename() && menu.Item(rename).Chosen() {
							form.Rename.Open(id, d.Name)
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
