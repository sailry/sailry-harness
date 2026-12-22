package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// hostPage is the chosen host's page data and UI state, made from the
// dataset as first shown.
func (a *App) hostPage() (*host.Host, *host.State) {
	if !a.Preview {
		if a.hostUI == nil {
			a.hostUI = map[string]*host.State{}
		}
		if a.hosts == nil {
			a.hosts = map[string]*host.Host{}
		}
		if a.hosts[a.Host] == nil {
			a.hosts[a.Host] = &host.Host{ID: a.Host, Name: "local_host_name", Local: true, Runtime: host.Runtime{Uptime: -1, NodeUptime: -1}}
		}
	}
	if a.Preview && a.hosts == nil {
		a.hosts, a.hostUI, a.samples = preview.HostPages(a.Data), map[string]*host.State{}, map[string]*sample{}
		for id, h := range a.hosts {
			x := &sample{metrics: h.Metrics}
			x.fetch.Start()
			a.samples[id], h.Metrics = x, nil
		}
	}
	st := a.hostUI[a.Host]
	if st == nil {
		st = &host.State{}
		a.hostUI[a.Host] = st
	}
	return a.hosts[a.Host], st
}

// sample is a host's first metrics sample, which the preview delivers
// after a load (Monitor's first sample): the monitor's loading cards and
// the processes' skeleton show until then.
type sample struct {
	fetch   preview.Fetch
	metrics *host.Metrics
}

// sample plays the host's first sample while its metrics show.
func (a *App) sample(c *ui.Context, h *host.Host) {
	if h == nil {
		return
	}
	x := a.samples[h.ID]
	if x == nil || !x.fetch.Loading {
		return
	}
	var cancel func()
	var tick func()
	tick = func() {
		if !x.fetch.Loading {
			return
		}
		if x.fetch.Advance(c.Now()) {
			cancel = c.After(preview.Tick, tick)
			return
		}
		h.Metrics = x.metrics
		a.Notify()
	}
	tick()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
}

// sidebarHostConnection reads the same live projection as the monitor. A
// directory entry alone does not establish that the host is connected.
func (a *App) sidebarHostConnection(id string) (connected, known bool) {
	if h := a.hosts[id]; h != nil && (h.Live || a.Preview || a.Demo()) {
		return !h.Offline, true
	}
	if a.Preview || a.Demo() {
		return true, true
	}
	return false, false
}

// OpenHost opens a device monitor without changing the selected conversation.
func (a *App) OpenHost(id string) {
	for _, device := range a.Data.Hosts {
		if device.ID == id {
			a.openHost(id, false)
			return
		}
	}
}

// openHost shows one host monitor, with
// its update dialog open when update is set.
func (a *App) openHost(id string, update bool) {
	if !a.RemoteHostsEnabled() {
		return
	}
	a.Host = id
	a.Navigate(HostPage)
	if update {
		h, st := a.hostPage()
		st.OpenUpdate(h)
	}
}

// addHost is Add host (Shell::add_host): the Connections page's add dialog,
// which settings draws.
func (a *App) addHost() {
	if !a.Settings.HasSection(settings.Connections) {
		return
	}
	a.Navigate(SettingsPage)
	a.Settings.Open(settings.Connections)
	a.Settings.AddHost()
}

// A peer may omit monitoring while keeping host connections and forwards.
func (a *App) hasDeviceMonitor() bool {
	h := a.hosts[a.Host]
	return a.DeviceManagementEnabled() && (h == nil || !h.MonitorUnavailable)
}

// RefreshHostMetrics publishes a sample to the mounted monitor only.
func (a *App) RefreshHostMetrics(id string) {
	if st := a.hostUI[id]; st != nil {
		st.Refresh()
	}
}

// hostView samples the monitor while the host page is visible.
func (a *App) hostView(c *ui.Context) {
	// Keep the monitor and its scroll state mounted through in-place samples.
	type target struct {
		id                                             string
		monitor, denied, revoke, stop, update, dialogs bool
	}
	selected := ui.NewMemo(func() target {
		a.Observe()
		act := a.hostActions()
		return target{a.Host, a.hasDeviceMonitor(), act.MonitorDenied, act.Revoke != nil, act.StopProcess != nil, act.Update != nil, act.Dialogs != nil}
	})
	ui.Dynamic(func() {
		view := selected.Get()
		h, st := a.hostPage()
		if view.monitor {
			a.sample(c, h)
		}
		host.Page(c, st, h, a.hostActions())
	})
	ui.DynamicOn(func() uint64 { a.Observe(); return a.hostRenameVersion }, func(uint64) {
		a.hostRename.Dialog(c, a.Settings.ConnectionActions)
	})
}

// hostActions are the monitored host's actions: the live controller's,
// and the window's own for what
// it leaves out.
func (a *App) hostActions() host.Actions {
	actions := host.Actions{}
	if a.Hooks.HostActions != nil {
		actions = a.Hooks.HostActions(a.Host)
	}
	if !a.hasDeviceMonitor() {
		actions.HideDeviceMetrics = true
		actions.StopProcess = nil
	}
	return actions
}

// hostName is a host's name as it shows. The preview names its hosts by i18n
// keys, and the local host is local_host_name until its Node names it. Any
// other name is a device's own: it shows as it is, not as the catalog's text
// for a key it happens to spell.
func (a *App) hostName(c *ui.Context, name string) string {
	if a.Preview || name == "local_host_name" {
		return i18n.T(c, name)
	}
	return name
}

// hostMenu keeps device operations on the monitor for that device.
func (a *App) hostMenu(c *ui.Context, m *kit.Menu) {
	h, st := a.hostPage()
	if h == nil {
		return
	}
	actions := a.hostActions()
	if h.Local && a.Settings.HasSection(settings.Connections) && (a.Hooks.EditHost != nil || !a.Demo()) && m.Item(i18n.T(c, "connection_action_edit")).Chosen() {
		if a.Hooks.EditHost != nil {
			a.Hooks.EditHost(a.Host)
			a.Notify()
		} else {
			a.notice(c)
		}
	}
	if act := a.Settings.ConnectionActions; !h.Local && act != nil && act.RenameHost != nil && m.Item(i18n.T(c, "workspace_rename")).Disabled(h.Revoking).Chosen() {
		a.hostRename.Open(h.ID, h.Name)
		a.hostRenameVersion++
		a.Notify()
	}
	if m.Item(i18n.T(c, "project_add")).Chosen() {
		a.Sidebar.OpenEditorAtHost(a.Host)
		a.Notify()
	}
	m.Separator()
	m.Submenu(i18n.T(c, "port_mappings"), func(sub *kit.Menu) { st.PortMenu(c, sub, h, actions) })
	if h.Update != nil && m.Item(i18n.T(c, "host_update")).Chosen() {
		st.OpenUpdate(h)
	}
	if actions.Revoke != nil {
		m.Separator()
		if m.Item(i18n.T(c, "live_revoke")).Danger().Disabled(h.Revoking).Chosen() {
			st.AskRevoke()
		}
	}
}
