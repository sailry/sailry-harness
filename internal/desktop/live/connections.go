package live

import (
	"context"
	"encoding/hex"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type connectionState struct {
	releases        hostReleaseCache
	syncRevision    uint64
	syncReading     bool
	syncTargets     map[string]protocol.ConfigurationFollowTarget
	syncRetry       time.Time
	endpoint        *link.Link
	claim           link.PairingClaim
	pairCancel      context.CancelFunc
	pairGeneration  uint64
	picker          *connectionPicker
	editor          *connectionNetworkEditor
	visible         bool
	sharing         bool
	shareGeneration uint64
	shareCancel     context.CancelFunc
	shareSelection  string
	shareChange     *connectionNetworkChange
	shareChangeKey  string
	localName       string
	revoking        map[string]bool
	revocations     map[protocol.NodeID]protocol.Request
	wsl             wslDistributions
}

// wslDistributions are the distributions the local Node found for the Add
// host dialog's WSL method. A failed read is tried again when the method or
// the dialog is opened again.
type wslDistributions struct {
	names                   []string
	loading, loaded, failed bool
}

func (r *Runtime) initConnectionActions() {
	if r.parent != nil || !r.App.RemoteHostsEnabled() {
		return
	}
	if r.connections == nil {
		name, _ := os.Hostname()
		r.connections = &connectionState{localName: name}
	}
	state := r.connections
	if r.network != nil {
		state.endpoint = r.network.endpoint
	}
	model := r.App.Settings.Model
	model.ConnectionActions = &settings.ConnectionActions{
		HostUpdate:    r.connectionUpdateRow,
		CheckHosts:    r.checkConnectedHosts,
		RunHostUpdate: r.runConnectionUpdate,
		RenameHost:    r.renameHost,
		Inspect:       func(device viewmodel.Device) { r.App.OpenHost(device.ID) },
		Add:           r.addConnection,
		CheckStatus:   r.checkSSHHost,
		Revoke:        r.revokeConnection,
		SaveNetwork:   r.saveConnectionNetwork,
		RetryShare:    func() { r.startConnectionShare(0, true) },
		BrowseKey: func(selected func(string)) {
			if r.pickKeyFile == nil {
				r.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Failed, i18n.T(c, "unavailable")) })
				return
			}
			r.pickKeyFile(func(path string) {
				if path != "" {
					r.enqueue(func(*ui.Context) { selected(path) })
				}
			})
		},
	}
	r.App.Hooks.EditHost = func(id string) {
		if !r.App.Settings.HasSection(settings.Connections) {
			return
		}
		for _, device := range r.projectDevices() {
			if device.ID == id && device.Local {
				r.App.Page = shell.SettingsPage
				r.App.Settings.Open(settings.Connections)
				r.editConnectionNetwork(device)
				return
			}
		}
	}
}

func (r *Runtime) connectionsOpen() bool {
	return r.settingsSectionVisible(settings.Connections) && r.App.Settings.HasNativePage(settings.Connections)
}

func (r *Runtime) connectionsFrame(c *ui.Context) {
	state := r.connections
	if state == nil {
		return
	}
	model := r.App.Settings.Model
	if !r.App.Settings.HasNativePage(settings.Connections) {
		return
	}
	model.ConnectionStage = r.sshProgress()
	if !r.connectionsOpen() {
		model.CloseConnectionDialogs()
	}
	if r.hostRelease().Published() && model.Adding() && model.ConnectionDraft().Method == settings.ByWSL {
		if !state.wsl.loading && !state.wsl.loaded && !state.wsl.failed {
			r.loadWSLDistributions()
		}
	} else {
		state.wsl.failed = false
		if !model.Adding() {
			state.wsl.loaded = false
		}
	}
	model.SetConnectionStatus(r.connectionStatus())
	r.connectionSyncFrame(c)
	visible := model.Sharing() || model.Adding() && model.ConnectionDraft().Method != settings.ByPairing
	if visible != state.visible {
		state.visible = visible
		if visible {
			var selected *protocol.NetworkSelection
			if state.endpoint != nil {
				selected = state.endpoint.NetworkSelection()
			}
			state.picker = r.newConnectionPicker(r.controller, nil, selected)
			r.startConnectionCatalog(state.picker)
		} else if state.picker != nil {
			state.picker.close()
			state.picker = nil
		}
	}
	if !(model.Adding() && model.ConnectionDraft().Method == settings.ByPairing) && state.pairCancel != nil {
		state.pairCancel()
		state.pairCancel = nil
		state.pairGeneration++
		model.ConnectionPending = false
	}
	if picker := state.picker; picker != nil {
		r.connectionPickerFrame(c, picker)
	}
	if model.Sharing() {
		_, key, _ := r.connectionShareDraft()
		if !state.sharing || state.shareSelection != key {
			delay := time.Duration(0)
			if state.sharing && state.picker != nil && state.picker.custom(model.ConnectionDraft().Relay) {
				delay = connectionRelayDebounce
			}
			r.startConnectionShare(delay, false)
		}
	} else if state.sharing {
		state.sharing = false
		r.stopConnectionShare()
		model.Share = settings.ShareState{}
		state.shareChange, state.shareChangeKey = nil, ""
	}
	if editor := state.editor; editor != nil {
		if model.NetworkEditor != editor.model {
			editor.cancel()
			if editor.picker != nil {
				editor.picker.close()
			}
			state.editor = nil
		} else if editor.picker != nil {
			r.connectionPickerFrame(c, editor.picker)
		}
	}
}

// connectionStatus is what the Connections page shows of the operations under
// way: the installation to check, the connection the Add host dialog saved,
// the projects it can be shared with, the WSL distributions and the pairings
// being removed.
func (r *Runtime) connectionStatus() settings.ConnectionStatus {
	state := r.connections
	status := settings.ConnectionStatus{
		SSHUnavailable: r.App != nil && r.App.Settings.HasSection(settings.Connections) && !r.App.SSHHostInstallEnabled(),
		WSLUnavailable: !r.hostRelease().Published(),
		Revoking:       state.revoking, Distributions: state.wsl.names,
		DistributionsLoading: state.wsl.loading, DistributionsLoaded: state.wsl.loaded,
	}
	if !r.App.Settings.Adding() {
		return status
	}
	local := r.controller.Target().String()
	for _, project := range r.App.Data.Projects {
		if project.Host == local {
			status.Projects = append(status.Projects, settings.ProjectChoice{ID: project.ID, Name: project.Name})
		}
	}
	if host := r.hostState(local); host != nil && host.install != nil {
		operation := host.install
		status.Recovery = sshRecoverable(operation)
		if operation.profile != nil {
			for _, method := range []settings.Method{settings.ByPassword, settings.ByPrivateKey, settings.ByKeyFile, settings.ByAgent} {
				if sshAuthentication(method) == string(operation.profile.Authentication) {
					status.Saved = method
				}
			}
		}
	}
	return status
}

// loadWSLDistributions asks the local Node for the WSL 2 distributions a
// Host can be installed in.
func (r *Runtime) loadWSLDistributions() {
	state := r.connections
	state.wsl.loading = true
	r.async(func() {
		output, err := r.controller.Do(r.ctx, protocol.Command{Kind: "list_wsl_distributions"})
		r.enqueue(func(c *ui.Context) {
			state.wsl.loading = false
			distributions, ok := detail[[]protocol.WslDistribution](output.Data)
			if err != nil || output.Kind != "wsl_distributions" || !ok {
				state.wsl.failed = true
				kit.Fail(c, kit.Failed, "host_wsl_load_failed", err)
				return
			}
			state.wsl.names = nil
			for _, distribution := range distributions {
				if distribution.Version == 2 {
					state.wsl.names = append(state.wsl.names, distribution.Name)
				}
			}
			state.wsl.loaded = true
		})
	})
}

func (r *Runtime) closeConnections() {
	if state := r.connections; state != nil {
		if state.pairCancel != nil {
			state.pairCancel()
		}
		if state.picker != nil {
			state.picker.close()
		}
		if state.editor != nil {
			state.editor.cancel()
			if state.editor.picker != nil {
				state.editor.picker.close()
			}
		}
		r.stopConnectionShare()
	}
}

func (r *Runtime) connectionDraftSelection(draft settings.ConnectionDraft) (protocol.NetworkSelection, error) {
	if state := r.connections; state != nil && state.picker != nil {
		return state.picker.draftSelection(draft.Relay, draft.Address)
	}
	if draft.Relay == 0 {
		return protocol.NetworkSelection{Kind: "direct"}, nil
	}
	address := strings.TrimSpace(draft.Address)
	if address == "" {
		return protocol.NetworkSelection{}, connectionFault(protocol.ErrorCodeInvalidRequest, "relay network is required")
	}
	return protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{address}}}, nil
}

func (r *Runtime) addConnection(draft settings.ConnectionDraft, completed func(bool)) {
	// Every other method installs a Host: over SSH or into WSL.
	if draft.Method != settings.ByPairing {
		r.addSSHHost(draft, completed)
		return
	}
	state := r.connections
	if state == nil || state.endpoint == nil {
		r.enqueue(func(c *ui.Context) {
			kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
			completed(false)
		})
		return
	}
	if state.pairCancel != nil {
		completed(false)
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	state.pairCancel = cancel
	state.pairGeneration++
	generation := state.pairGeneration
	r.App.Settings.ConnectionPending = true
	origin := r.Preferences.Data.Pairing
	endpoint := state.endpoint
	r.async(func() {
		defer cancel()
		// The invitation carries the existing Host's route. Selecting a
		// network belongs to installing or sharing a Host, not claiming it.
		_, err := endpoint.PairPINForRole(ctx, origin, draft.Code, &state.claim, link.PairingHost)
		r.enqueue(func(c *ui.Context) {
			if state.pairGeneration != generation {
				return
			}
			state.pairCancel = nil
			r.App.Settings.ConnectionPending = false
			if err != nil {
				outcome, key := kit.Failed, "pairing_failed"
				if faultCode(err) == protocol.ErrorCodeWrongTarget {
					key = "connections_phone_code"
				} else if faultCode(err) == protocol.ErrorCodeOutcomeUnknown {
					outcome, key = kit.Uncertain, "chat_action_unknown"
				} else if faultCode(err) == protocol.ErrorCodeConflict {
					outcome = kit.Conflict
				}
				kit.Toast(c, outcome, i18n.T(c, key))
			} else {
				kit.Toast(c, kit.Done, i18n.T(c, "pairing_success"))
			}
			completed(err == nil)
		})
	})
}

func (r *Runtime) revokeConnection(device viewmodel.Device) {
	if !device.Local {
		r.revokeNode(device.ID, nil)
	}
}

// revokeNode removes the trust in a paired Node; finished, when set, runs on
// the UI thread once the outcome is known, also when nothing was sent.
func (r *Runtime) revokeNode(node string, finished func()) {
	decoded, err := hex.DecodeString(node)
	if r.connections == nil || r.connections.endpoint == nil || err != nil || len(decoded) != len(protocol.NodeID{}) {
		if finished != nil {
			r.enqueue(func(*ui.Context) { finished() })
		}
		return
	}
	var id protocol.NodeID
	copy(id[:], decoded)
	// A pairing is removed once; its row shows the removal until it ends.
	state := r.connections
	if state.revoking[node] {
		if finished != nil {
			r.enqueue(func(*ui.Context) { finished() })
		}
		return
	}
	if state.revoking == nil {
		state.revoking = map[string]bool{}
	}
	state.revoking[node] = true
	if state.revocations == nil {
		state.revocations = map[protocol.NodeID]protocol.Request{}
	}
	request, retained := state.revocations[id]
	if !retained {
		request = r.controller.Prepare(protocol.Command{Kind: "identity", Data: protocol.IdentityCommand{Kind: "revoke_device", Data: protocol.RevokeDevice{Device: id, ConfirmLast: true}}})
		state.revocations[id] = request
	}
	controller := r.controller
	r.async(func() {
		var address link.EndpointAddress
		address.ID = id
		_, err := client.RemoveHost(r.ctx, state.endpoint, address, func(local context.Context) error { _, err := controller.Settle(local, request); return err })
		r.enqueue(func(c *ui.Context) {
			delete(state.revoking, node)
			if !client.Retained(err) {
				delete(state.revocations, id)
			}
			if finished != nil {
				finished()
			}
			if err != nil {
				r.report(c, err, "pairing_failed")
			} else if r.Preferences.Data.Devices != nil {
				delete(*r.Preferences.Data.Devices, node)
				r.hostNamesRevision++
			}
		})
	})
}

// renameHost changes only this desktop's label, including for offline hosts.
// An empty alias resumes following the name reported by the executor.
func (r *Runtime) renameHost(id, alias string) bool {
	state := r.hosts[id]
	if state == nil || state.view.Local || state.view.Revoking || !r.Preferences.Readable {
		return false
	}
	devices := r.Preferences.Data.Devices
	if devices == nil || *devices == nil {
		devices = &map[string]preferences.Device{}
		r.Preferences.Data.Devices = devices
	}
	device, known := (*devices)[id]
	if !known {
		device.Execution = true
	}
	device.Alias = alias
	(*devices)[id] = device
	r.projectHosts(r.App.Data)
	return true
}

func (r *Runtime) projectDevices() []viewmodel.Device {
	var peers []networkPeer
	if r.network != nil {
		peers = r.network.snapshot()
	}
	return r.projectPeerDevices(peers)
}

// The local device comes first, followed by one device per peer in snapshot
// order. Hosts and Settings must use the same snapshot, even across reconnects.
func (r *Runtime) projectPeerDevices(peers []networkPeer) []viewmodel.Device {
	localID := r.hostIDString()
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	name := ""
	if r.connections != nil {
		name = r.connections.localName
	}
	// A Host's system version is what it answered inspect_host with.
	system := func(id string) string {
		if state := r.localRuntime().hosts[id]; state != nil && state.info != nil {
			return strings.TrimSpace(stringValue(state.info.OsVersion))
		}
		return ""
	}
	devices := make([]viewmodel.Device, 1, 1+len(peers))
	devices[0] = viewmodel.Device{ID: localID, Name: name, Platform: platform, Execution: true, Local: true, Online: r.controller.Connected(),
		OS: system(localID), Version: link.CurrentProductVersion()}
	if known := r.Preferences.Data.Devices; known == nil || *known == nil {
		r.Preferences.Data.Devices = new(make(map[string]preferences.Device, cap(devices)))
	}
	known := *r.Preferences.Data.Devices
	for _, peer := range peers {
		id := peer.address.ID.String()
		remembered, exists := known[id]
		device := viewmodel.Device{ID: id, Execution: true, Online: peer.online}
		if peer.trust.Direction == link.DirectionController {
			// Only an authenticated shell is a phone. A desktop that uses
			// this machine as its executor has a separate owner here.
			device.Controller = peer.trust.HasNode == nil || *peer.trust.HasNode
		}
		if exists {
			device.Execution = remembered.Execution
			if remembered.Name != nil {
				device.Name = *remembered.Name
			}
			if remembered.Platform != nil {
				device.Platform = *remembered.Platform
			}
		}
		if peer.info.Platform != "" {
			device.Execution, device.Platform = peer.info.Execution, peer.info.Platform
			if peer.info.Name != nil {
				device.Name = *peer.info.Name
			}
			device.OS, device.Version = system(id), stringValue(peer.info.SoftwareVersion)
		}
		if device.Name == "" {
			device.Name = peer.rememberedName
		}
		if device.Online && peer.connection.Route != nil {
			device.Route = string(*peer.connection.Route)
			if peer.connection.RTTMS != nil {
				device.RTT = int(*peer.connection.RTTMS)
			}
		}
		if peer.trust.Direction.Valid() {
			device.Execution = peer.trust.Direction.AllowsOutbound() && device.Execution
		}
		if r.connections != nil {
			if target, ok := r.connections.syncTargets[id]; ok {
				device.SyncStatus, device.CachedPlugins = target.Status, target.CachedPlugins
				if target.Error != nil {
					device.SyncError = target.Error.Message
				}
			}
		}
		devices = append(devices, device)
	}
	// Device preferences belong to the UI thread. Connection and progress
	// updates must not copy the full history of previously paired machines.
	for i, device := range devices {
		old, found := known[device.ID]
		remembered := preferences.Device{
			Execution: device.Execution, Alias: old.Alias,
			Name: deviceString(old.Name, device.Name), Platform: deviceString(old.Platform, device.Platform),
		}
		if !found || remembered != old {
			known[device.ID] = remembered
			r.hostNamesRevision++
		}
		if !device.Local && device.Execution && remembered.Alias != "" {
			devices[i].Name = remembered.Alias
		}
	}
	if !slices.Equal(r.App.Settings.Devices, devices) {
		r.App.Settings.Devices = devices
	}
	return r.App.Settings.Devices
}

func deviceString(previous *string, value string) *string {
	if value == "" {
		return nil
	}
	if previous != nil && *previous == value {
		return previous
	}
	return new(value)
}

func connectionFault(code protocol.ErrorCode, message string) error {
	return &protocol.Fault{Code: code, Message: message}
}

func (r *Runtime) reportConnection(c *ui.Context, err error, fallback string) {
	outcome, key := kit.Failed, fallback
	switch faultCode(err) {
	case protocol.ErrorCodeConflict, protocol.ErrorCodeRevisionConflict:
		outcome, key = kit.Conflict, "host_network_conflict"
	case protocol.ErrorCodeOutcomeUnknown:
		outcome, key = kit.Uncertain, "host_network_unknown"
	}
	kit.Toast(c, outcome, i18n.T(c, key))
	kit.RecordFailure("desktop", fallback, outcome, err)
}
