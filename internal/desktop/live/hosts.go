package live

import (
	"context"
	"errors"
	"maps"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type liveHost struct {
	node          protocol.NodeID
	view          *host.Host
	owner         *Runtime
	info          *protocol.HostInfo
	infoSnapTools []protocol.HostTool
	infoPending   bool
	infoCancel    context.CancelFunc
	monitorDenied bool
	infoNext      time.Time
	infoError     string
	// linkError is why the Link does not reach the host now, "" once it
	// does: a copy key for a protocol mismatch, else the Link's own reason.
	linkError      string
	metricsCancel  context.CancelFunc
	metricsTimer   func()
	metricsUI      *ui.Context
	metricsPending bool
	metricsNext    time.Time
	metricsEpoch   uint64
	metricsDemand  bool
	metricsDetail  bool
	metricsError   string
	sample         *protocol.HostMetricsSample
	// metrics is the last sample as the page shows it, whose history the
	// next one continues (host.Metrics.Follow).
	metrics *host.Metrics
	install *sshInstallation
	update  *hostUpdate

	projectedOwner         *Runtime
	projectedClient        *client.Client
	projectedRev           uint64
	projectedSources       []string
	projectedTools         []protocol.HostTool
	projectedAlias         string
	projectedConnected     bool
	projectedInfo          *protocol.HostInfo
	projectedInfoError     string
	projectedLinkError     string
	projectedUpdatePhase   host.Phase
	projectedUpdateTarget  string
	projectedVersion       string
	projectedInstallActive bool
}

type hostsProjectionKey struct {
	valid             bool
	data              *viewmodel.Data
	localNode         protocol.NodeID
	localName         string
	devices           *map[string]preferences.Device
	network           *Network
	networkRev        uint64
	networkPeers      int
	resourceCatalog   *protocol.ResourceCatalog
	bindingsLen       int
	hostPage          string
	hostsLen          int
	projectedHostsLen int
	hostReleasePub    bool
}

func (r *Runtime) hostIDString() string {
	target := r.controller.Target()
	if r.localHostID == "" || r.localHostIDNode != target {
		r.localHostIDNode = target
		r.localHostID = target.String()
	}
	return r.localHostID
}

func (r *Runtime) currentHostsProjectionKey(d *viewmodel.Data) hostsProjectionKey {
	networkRev, networkPeers := r.network.version()
	var localName string
	if r.connections != nil {
		localName = r.connections.localName
	}
	return hostsProjectionKey{
		valid:             true,
		data:              d,
		localNode:         r.controller.Target(),
		localName:         localName,
		devices:           r.Preferences.Data.Devices,
		network:           r.network,
		networkRev:        networkRev,
		networkPeers:      networkPeers,
		resourceCatalog:   r.resourceCatalog,
		bindingsLen:       len(r.bindings),
		hostPage:          r.App.Host,
		hostsLen:          len(r.hosts),
		projectedHostsLen: len(d.Hosts),
		hostReleasePub:    r.hostRelease().Published(),
	}
}

func (r *Runtime) hostsNeedProject(d *viewmodel.Data) bool {
	if r.parent != nil || d == nil {
		return false
	}
	if !r.hostsProjection.valid || r.hostsProjection != r.currentHostsProjectionKey(d) {
		return true
	}
	for id, state := range r.hosts {
		expectedOwner := r
		if !state.view.Local {
			expectedOwner = r.bindings[id]
		}
		if state.owner != expectedOwner || state.projectedOwner != state.owner {
			return true
		}
		if state.owner != nil && (state.projectedClient != state.owner.controller || state.projectedConnected != state.owner.controller.Connected()) {
			return true
		}
		if state.projectedAlias != r.hostAlias(id) || state.capabilitiesChanged() {
			return true
		}
		if state.projectedInfo != state.info || state.projectedInfoError != state.infoError || state.projectedLinkError != state.linkError || state.projectedVersion != state.view.Runtime.Version {
			return true
		}
		if state.view.Update != nil && (state.projectedUpdatePhase != state.view.Update.Phase || state.projectedUpdateTarget != state.view.Update.Target) {
			return true
		}
		installActive := state.install != nil && state.install.active
		if state.projectedInstallActive != installActive {
			return true
		}
	}
	return false
}

// Session activity advances the same Client revision as host capabilities.
// Check only the host fields on a new immutable snapshot, without cloning them.
func (s *liveHost) capabilitiesChanged() bool {
	c := s.projectedClient
	if c == nil || c.Revision() == s.projectedRev {
		return false
	}
	snap, rev := c.ReadSnapshot()
	if !slices.Equal(snap.ProjectSources, s.projectedSources) || !hostToolsEqual(snap.HostTools, s.projectedTools) {
		return true
	}
	s.projectedRev = rev
	return false
}

// A new sidebar projection can share the previous immutable host list. The
// same dependencies govern the follow-up check after queued callbacks run.
func (r *Runtime) projectUpdatedHosts(d *viewmodel.Data) {
	if r.hostsNeedProject(r.App.Data) {
		r.projectHosts(d)
		return
	}
	d.Hosts = r.App.Data.Hosts
	r.hostsProjection.data = d
}

func (r *Runtime) initHosts() {
	if r.parent != nil {
		return
	}
	if r.hosts == nil {
		r.hosts = map[string]*liveHost{}
	}
	r.App.Hooks.HostActions = r.hostActions
	r.projectHosts(r.App.Data)
}

func (r *Runtime) closeHosts() {
	if r.parent != nil {
		return
	}
	for _, state := range r.hosts {
		state.cancelMonitorProbes()
	}
}

func (r *Runtime) ensureHost(id string, owner *Runtime, local bool) *liveHost {
	state := r.hosts[id]
	if state == nil {
		state = &liveHost{owner: owner, view: &host.Host{ID: id, Live: true, Local: local, Detail: "host_unknown", Runtime: host.Runtime{Uptime: -1, NodeUptime: -1}}}
		if local {
			state.view.Name = localHostNameKey
		} else {
			state.view.Name = shortNodeID(id)
			state.view.Update = &host.Update{Phase: host.Idle, Progress: -1}
			state.update = &hostUpdate{}
		}
		r.hosts[id] = state
	}
	if state.owner != owner || !state.projectedConnected && owner != nil && owner.controller.Connected() {
		state.cancelMonitorProbes()
		state.view.MonitorUnavailable, state.monitorDenied = false, false
		state.metricsNext, state.infoNext = time.Time{}, time.Time{}
		state.owner = owner
	}
	if owner != nil {
		state.node = owner.controller.Target()
	}
	return state
}

func (r *Runtime) projectHosts(d *viewmodel.Data) {
	if r.parent != nil || d == nil {
		return
	}
	if r.hosts == nil {
		r.hosts = map[string]*liveHost{}
	}
	// Capture the network revision before copying the peers so a concurrent
	// peer change cannot be marked as projected before we have observed it.
	key := r.currentHostsProjectionKey(d)
	localID := r.hostIDString()
	local := r.ensureHost(localID, r, true)
	local.view.Runtime.Version = link.CurrentProductVersion()
	local.view.Runtime.ProtocolMin, local.view.Runtime.ProtocolMax = int(protocol.VERSION), int(protocol.VERSION)
	if local.view.OS == "" {
		local.view.OS = hostOS(runtime.GOOS)
	}
	order := []string{localID}
	peerClients := map[string]*client.Client{}
	for _, state := range r.hosts {
		if state.update != nil {
			state.update.paired = false
		}
	}
	var peers []networkPeer
	if r.network != nil {
		peers = r.network.snapshot()
		devices := r.projectPeerDevices(peers)
		for i, peer := range peers {
			device := devices[i+1]
			id := device.ID
			if peer.controller != nil {
				peerClients[id] = peer.controller
			}
			if !device.Execution {
				continue
			}
			state := r.ensureHost(id, r.bindings[id], false)
			state.node = peer.address.ID
			if state.update != nil {
				state.update.paired = peer.trust.Direction.AllowsOutbound()
			}
			state.view.Name = shortNodeID(id)
			if device.Name != "" {
				state.view.Name = device.Name
			}
			if device.Platform != "" {
				state.view.OS = hostOS(device.Platform)
			}
			if peer.info.Name != nil && strings.TrimSpace(*peer.info.Name) != "" {
				state.view.Name = *peer.info.Name
			}
			if peer.info.SoftwareVersion != nil {
				state.view.Runtime.Version = *peer.info.SoftwareVersion
			}
			if peer.info.Platform != "" {
				state.view.OS = hostOS(peer.info.Platform)
			}
			if peer.info.Protocol != nil {
				state.view.Runtime.ProtocolMin, state.view.Runtime.ProtocolMax = int(*peer.info.Protocol), int(*peer.info.Protocol)
			}
			state.linkError = hostLinkError(peer.err)
			order = append(order, id)
		}
	}
	if r.App.RemoteHostsEnabled() && r.resourceCatalog != nil {
		for _, source := range r.resourceCatalog.Sources {
			id := source.Node.String()
			if slices.Contains(order, id) || restrictedResourceSource(source) {
				continue
			}
			state := r.ensureHost(id, r.bindings[id], false)
			state.node = source.Node
			state.view.Name = shortNodeID(id)
			if source.Name != "" {
				state.view.Name = source.Name
			}
			if source.Platform != "" {
				state.view.OS = hostOS(source.Platform)
			}
			order = append(order, id)
		}
	}
	present := map[string]*host.Host{}
	d.Hosts = nil
	for _, id := range order {
		state := r.hosts[id]
		projectHost(state)
		state.projectedAlias = r.hostAlias(id)
		if !state.view.Local && state.projectedAlias != "" {
			state.view.Name = state.projectedAlias
		}
		present[id] = state.view
		name := state.view.Name
		if state.view.Local {
			name = "local_host_name"
		}
		var hostClient *client.Client
		if state.owner != nil {
			hostClient = state.owner.controller
		} else {
			hostClient = peerClients[id]
		}
		caps := effectiveHostCapabilities(state, hostClient)
		state.projectedClient, state.projectedRev = hostClient, caps.snapRev
		state.projectedSources, state.projectedTools = caps.projectSources, caps.snapTools
		d.Hosts = append(d.Hosts, viewmodel.Host{
			ID:             id,
			Name:           name,
			Platform:       state.view.OS,
			Local:          state.view.Local,
			Update:         r.hostUpdateAvailable(state),
			ProjectSources: caps.projectSources,
			Tools:          caps.tools,
			CanClone:       caps.canClone,
		})
	}
	for id, state := range r.hosts {
		if present[id] == nil && (state.install == nil || !state.install.active) {
			state.cancelMonitorProbes()
			delete(r.hosts, id)
		}
	}
	if present[r.App.Host] == nil {
		r.App.Host = localID
	}
	r.App.SetHosts(present)
	for _, state := range r.hosts {
		state.projectedOwner = state.owner
		state.projectedConnected = !state.view.Offline
		state.projectedInfo = state.info
		state.projectedInfoError = state.infoError
		state.projectedLinkError = state.linkError
		state.projectedVersion = state.view.Runtime.Version
		if state.view.Update != nil {
			state.projectedUpdatePhase = state.view.Update.Phase
			state.projectedUpdateTarget = state.view.Update.Target
		}
		state.projectedInstallActive = state.install != nil && state.install.active
	}
	key.hostPage, key.devices = r.App.Host, r.Preferences.Data.Devices
	key.hostsLen, key.projectedHostsLen = len(r.hosts), len(d.Hosts)
	// Periodic discovery, link telemetry and status probes can advance
	// the network revision without changing any historical name.
	names := r.collectHostNames(d, peers, false)
	if key.devices != r.hostsProjection.devices || key.localNode != r.hostsProjection.localNode || !maps.Equal(names, r.projectedNames) {
		r.projectedNames = names
		r.hostNamesRevision++
	}
	r.hostsProjection = key
}

// hostLinkError is what the host's page says of a Link failure: the copy
// key that names which side to update when the protocol versions differ,
// which alone decide compatibility, else the failure's own text.
func hostLinkError(err error) string {
	if err == nil {
		return ""
	}
	var failure *protocol.Fault
	if errors.As(err, &failure) && failure.Details != nil {
		if mismatch, ok := failure.Details.Data.(protocol.FaultDetailsVersionMismatchPayload); ok {
			switch {
			case mismatch.UpdateHost && mismatch.Unverified:
				return "host_version_unknown"
			case mismatch.UpdateHost:
				return "host_version_older"
			case mismatch.Unverified:
				return "controller_version_unknown"
			}
			return "host_version_newer"
		}
	}
	return err.Error()
}

// hostOS is a platform's family, the one every view marks a host by.
func hostOS(value string) string { return icons.Family(value) }

func projectHost(state *liveHost) {
	view := state.view
	view.Runtime.Error = state.infoError
	if state.linkError != "" {
		view.Runtime.Error = state.linkError
	}
	if view.Update != nil && view.Update.Phase == host.Idle {
		view.Update.Current = view.Runtime.Version
	}
	if state.info != nil {
		info := state.info
		// The local device is named Local everywhere, not by its hostname.
		if !view.Local && info.Name != nil && strings.TrimSpace(*info.Name) != "" {
			view.Name = *info.Name
		}
		// The Node names its system (a Linux distribution's ID); an unknown
		// one keeps the family its link reported.
		if info.Os != nil {
			if family := hostOS(*info.Os); family != "" {
				view.OS = family
			}
		}
		var details []string
		for _, part := range []*string{info.Os, info.OsVersion, info.Architecture} {
			if part != nil && strings.TrimSpace(*part) != "" {
				details = append(details, *part)
			}
		}
		// The platform is the header's line, before the versions.
		view.Detail = strings.Join(details, " ")
		// The computer's uptime and the Node's are two facts: a Node started
		// minutes ago on a computer up for days shows both.
		view.Runtime.Uptime, view.Runtime.NodeUptime = seconds(info.HostUptimeSecs), seconds(info.NodeUptimeSecs)
		view.Runtime.Known = true
	}
	view.Offline = state.owner == nil || !state.owner.controller.Connected()
}

// seconds is a count of seconds as a duration, the longest one for a count
// past it.
func seconds(count uint64) time.Duration {
	return time.Duration(min(count, uint64((1<<63-1)/int64(time.Second)))) * time.Second
}

func (r *Runtime) hostsFrame(c *ui.Context) {
	if r.parent != nil {
		return
	}
	if r.hosts == nil {
		r.initHosts()
	}
	if r.hostsNeedProject(r.App.Data) {
		r.projectHosts(r.App.Data)
	}
	if !r.App.RemoteHostsEnabled() {
		return
	}
	now := c.Now()
	selected := ""
	if r.App.Page == shell.HostPage {
		selected = r.App.Host
	} else if node, _, shown := r.App.ProjectOwner(); shown {
		// Keep the project host visible even while its client is disconnected.
		selected = node
	} else if owner := r.selectedRuntime(); owner != nil {
		selected = owner.hostIDString()
	}
	// Keep the snapshot-backed host and project directory in all products.
	// Background management probes belong to the assembled Connections UI.
	monitor := r.App.DeviceManagementEnabled()
	management := monitor && r.App.Settings.HasNativePage(settings.Connections)
	footer := management && r.App.Settings.SidebarMetrics && r.App.NavShown()
	if management && r.connections != nil && r.network != nil && r.network.endpoint != nil {
		r.hostUpdatesFrame(c)
	}
	for id, state := range r.hosts {
		// The host's page is its monitor: it samples in detail while it
		// shows, as the reference's bind_host_monitor, whether or not the
		// summary column is open.
		enabled := monitor && !state.view.MonitorUnavailable
		detailed := enabled && r.App.Page == shell.HostPage && r.App.Host == id
		demand := detailed || enabled && footer && selected == id
		if state.owner != nil && (enabled && management && state.info == nil || detailed) {
			if !state.infoPending && !now.Before(state.infoNext) {
				r.readHostInfo(state)
			}
			if r.App.Page == shell.HostPage && r.App.Host == id {
				r.wakeAfter(c, 30*time.Second)
			}
		}
		if enabled || state.metricsDemand {
			r.hostMetricsFrame(c, state, demand, detailed)
		}
		if state.install != nil {
			r.sshFrame(c, state.install)
		}
		if state.update != nil && state.update.form && (r.App.Page != shell.HostPage || r.App.Host != id) {
			state.update.form = false
			if state.install != nil && state.install.active {
				r.cancelSSH(state.install)
				state.view.Update.Phase = host.Staged
			}
		}
	}
	r.App.Sidebar.FooterHost = selected
	r.projectSidebarMetrics(selected, footer)
}

func (r *Runtime) readHostInfo(state *liveHost) {
	if !r.App.DeviceManagementEnabled() || state.view.MonitorUnavailable || state.owner == nil || state.infoPending {
		return
	}
	owner := state.owner
	ctx, cancel := context.WithCancel(owner.ctx)
	state.infoPending, state.infoCancel = true, cancel
	_, snapTools, _ := owner.controller.HostCapabilities()
	r.async(func() {
		output, err := owner.controller.Do(ctx, protocol.Command{Kind: "inspect_host"})
		info, ok := detail[protocol.HostInfo](output.Data)
		if err == nil && (output.Kind != "host_info" || !ok || info.Node != owner.controller.Target()) {
			err = errors.New("Host information response belongs to another Node")
		}
		r.enqueue(func(c *ui.Context) {
			defer cancel()
			if r.hosts[state.view.ID] != state || state.owner != owner || ctx.Err() != nil {
				return
			}
			state.infoPending, state.infoCancel = false, nil
			state.infoNext = c.Now().Add(30 * time.Second)
			if state.disableMonitorOnFault(err) {
				r.projectHosts(r.App.Data)
				return
			}
			if err != nil {
				state.infoError = err.Error()
			} else {
				state.info, state.infoSnapTools, state.infoError = &info, snapTools, ""
			}
			r.projectHosts(r.App.Data)
		})
	})
}

func (r *Runtime) hostActions(id string) host.Actions {
	actions := r.portActions(id)
	actions.Update = func(expected host.Update) { r.advanceHostUpdate(id, expected) }
	root := r.localRuntime()
	if state := root.hosts[id]; state != nil && !state.view.Local && root.connections != nil && root.connections.endpoint != nil {
		actions.Revoke = func() { root.revokeHost(state) }
	}
	if state := root.hosts[id]; root.App.DeviceManagementEnabled() && state != nil {
		actions.MonitorDenied = state.monitorDenied
		if !state.view.MonitorUnavailable {
			actions.StopProcess = func(process host.Process, force bool) { root.stopHostProcess(state, process, force) }
		}
	}
	actions.Dialogs = func(c *ui.Context) {
		if state := r.hostState(id); state != nil && state.update != nil {
			r.hostUpdateFrame(c, state)
		}
	}
	return actions
}

// revokeHost removes a paired host's pairing, as Settings › Connections
// does: its page and the rail's menu disable Remove pairing meanwhile, and
// the host leaves the list with its peer.
func (r *Runtime) revokeHost(state *liveHost) {
	if state.view.Revoking {
		return
	}
	state.view.Revoking = true
	r.revokeNode(state.view.ID, func() { state.view.Revoking = false })
}

// stopHostProcess asks the host's own Node to end a process the page's
// monitor listed, by force when force is set, as the reference's
// stop_process (live/host/process_actions.rs). The Node signals it only
// while its start is still the listed one. One request runs for a host at a
// time; its outcome is a toast, and a request whose result is not known is
// never sent again.
func (r *Runtime) stopHostProcess(state *liveHost, process host.Process, force bool) {
	owner := state.owner
	if !r.App.DeviceManagementEnabled() || state.view.MonitorUnavailable || owner == nil || state.view.Stopping || !process.Stoppable() {
		return
	}
	state.view.Stopping = true
	r.async(func() {
		output, err := owner.controller.Do(owner.ctx, protocol.Command{Kind: "stop_host_process", Data: protocol.CommandStopHostProcessPayload{
			Pid: process.PID, StartedAtSecs: process.Started, Force: force,
		}})
		r.enqueue(func(c *ui.Context) {
			state.view.Stopping = false
			outcome, key := processStopOutcome(output, err)
			if outcome == kit.Done {
				kit.Message(c, i18n.T(c, key))
				return
			}
			kit.Toast(c, outcome, i18n.T(c, key))
		})
	})
}

// processStopOutcome is how a stop request ended and its toast's i18n key.
// A refusal the Node gives is a failure with its reason; a process whose
// start changed is a conflict; a result that did not arrive, or is not the
// signal's, is uncertain.
func processStopOutcome(output protocol.Output, err error) (kit.Outcome, string) {
	if err == nil {
		if output.Kind == "host_process_signalled" {
			return kit.Done, "host_process_stop_sent"
		}
		return kit.Uncertain, "host_process_uncertain"
	}
	switch faultCode(err) {
	case protocol.ErrorCodeNotFound:
		return kit.Failed, "host_process_gone"
	case protocol.ErrorCodeConflict:
		return kit.Conflict, "host_process_changed"
	case protocol.ErrorCodePermissionDenied:
		return kit.Failed, "host_process_protected"
	case protocol.ErrorCodeOutcomeUnknown, "":
		return kit.Uncertain, "host_process_uncertain"
	}
	return kit.Failed, "host_process_stop_failed"
}

func (r *Runtime) hostState(id string) *liveHost {
	return r.localRuntime().hosts[id]
}
