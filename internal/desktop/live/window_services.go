package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type syncedNodeEntry struct {
	id             protocol.NodeID
	client         *client.Client
	label          string
	local          bool
	projectSources []string
	tools          []protocol.HostTool
	snapTools      []protocol.HostTool
	canClone       bool
	snapRev        uint64
	hasSnap        bool
	credentials    map[protocol.CredentialID]protocol.Credential
	credKey        string
	modelOptions   []kit.ModelOption
	providerRev    uint64
	presetCount    int
}

type usageWatchEntry struct {
	close func()
}

type windowViewHost struct {
	runtime *Runtime
	mounts  map[*nativeWindowResource]struct{}

	mu              sync.Mutex
	closed          bool
	synced          bool
	locale          string
	syncedNodes     map[protocol.NodeID]syncedNodeEntry
	rememberedNames map[protocol.NodeID]string
	namesRevision   uint64
	namesPrefs      uint64
	network         *Network
	demoOn          bool
	demoUsage       *preview.Usage
	demoRevision    uint64
	changeSubs      map[uint64]func()
	nextSubID       uint64
	clientUnsubs    map[*client.Client]func()
	netUnsub        func()
	observedNet     *Network
	watches         map[*usageWatchEntry]struct{}
	panelTabs       map[panel.Tab]uint64
	panelTabSeq     uint64
	docTabs         map[string]*documentTabPreview
}

func (h *windowViewHost) services() view.Services {
	r, controller := h.runtime, h.runtime.controller
	h.syncState(true)
	r.nativeWindowResources = append(r.nativeWindowResources, nativeWindowResource{
		beforeFrame: func() { h.syncState(false) },
		close:       h.close,
	})
	services := view.Services{
		Node: controller.Target(), Connected: func() bool { return h.open() && controller.Connected() },
		Next: h.next, Post: h.post, Wake: r.wake,
		Async: func(work func()) bool { return work != nil && h.open() && r.async(work) },
		Prepare: func(command protocol.Command) protocol.Request {
			if !h.open() {
				return protocol.Request{}
			}
			return controller.Prepare(command)
		},
		Execute: func(ctx context.Context, request protocol.Request) (protocol.Output, error) {
			return windowRequest(h, ctx, request, controller.Execute)
		},
		Settle: func(ctx context.Context, request protocol.Request) (protocol.Output, error) {
			return windowRequest(h, ctx, request, controller.Settle)
		},
		Resolve: h.resolve,
		Outcome: func(ctx context.Context, request protocol.Request) (protocol.RequestOutcome, error) {
			return windowRequest(h, ctx, request, controller.Outcome)
		},
		Nodes:            h.nodes,
		NodeLabel:        h.nodeLabel,
		NodeAvailability: h.nodeAvailability,
		ModelOptions:     h.modelOptions,
		PrepareOn:        h.prepareOn,
		ExecuteOn:        h.executeOn,
		SettleOn:         h.settleOn,
		ResolveOn:        h.resolveOn,
		OutcomeOn:        h.outcomeOn,
		Snapshot:         h.snapshot,
		SessionExists:    h.sessionExists,
		ProviderAccount:  h.providerAccount,
		Credentials:      h.credentials,
		OpenSession:      h.openSession,
		OpenArtifact:     h.openArtifact,
		OpenDocumentTab:  h.openDocumentTab,
		OpenDraftAt:      h.openDraftAt,
		OpenRosterEditor: h.openRosterEditor,
		ReadMemories:     h.readMemories,
		OpenMemory:       func(node protocol.NodeID, filter view.MemoryFilter) bool { return h.openMemory(node, filter, false) },
		NewMemory:        func(node protocol.NodeID, filter view.MemoryFilter) bool { return h.openMemory(node, filter, true) },
		RevealDetails:    h.revealDetails,
		OpenPanelTab:     h.openPanelTab,
		UpdatePanelTab:   h.updatePanelTab,
		ClosePanelTab:    h.closePanelTab,
		SendMessage:      h.sendMessage,
		FillSessionDraft: h.fillSessionDraft,
		OpenPage:         h.openPage,
		HTMLView:         h.htmlView,
		DocumentView:     h.documentView,
		Unread:           h.unread,
		HintDismissed: func(key string) bool {
			return h.open() && r.Preferences.Data.DismissedHints != nil && (*r.Preferences.Data.DismissedHints)[key]
		},
		DismissHint: func(key string) {
			if !h.open() || key == "" {
				return
			}
			if r.Preferences.Data.DismissedHints == nil {
				m := map[string]bool{}
				r.Preferences.Data.DismissedHints = &m
			}
			(*r.Preferences.Data.DismissedHints)[key] = true
		},
		OnChange:          h.onChange,
		Usage:             h.usageServices(),
		ProjectActions:    h.projectActions(),
		MountConversation: h.mountConversation,
		PickFiles:         h.pickFiles, PickFilesOf: h.pickFilesOf, PickFolder: h.pickFolder, PickDestination: h.pickDestination, PickSecret: h.pickSecret,
		WriteClipboard: h.writeClipboard, Preview: h.preview,
		OpenSource: h.openSource, OpenDestination: h.openDestination, ImportFile: h.importFile,
		Upload: h.upload, Download: h.download, ReleaseStream: h.releaseStream,
	}
	if r.Preferences != nil && filepath.IsAbs(r.Preferences.Path) {
		services.ProfileDir = filepath.Dir(r.Preferences.Path)
	}
	services.OpenConnectorAccount = h.openConnectorAccount
	h.installTerminalServices(&services)
	return services
}

func (h *windowViewHost) unread(page string) int {
	if !h.open() {
		return 0
	}
	return h.runtime.localRuntime().unreadNotices(page)
}

func (h *windowViewHost) close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	h.changeSubs = nil
	clientUnsubs := h.clientUnsubs
	h.clientUnsubs = nil
	netUnsub := h.netUnsub
	h.netUnsub = nil
	h.observedNet = nil
	watches := make([]*usageWatchEntry, 0, len(h.watches))
	for entry := range h.watches {
		watches = append(watches, entry)
	}
	h.watches = nil
	panelTabs := make([]panel.Tab, 0, len(h.panelTabs))
	for tab := range h.panelTabs {
		panelTabs = append(panelTabs, tab)
	}
	h.panelTabs = nil
	docTabs := make([]*documentTabPreview, 0, len(h.docTabs))
	for _, entry := range h.docTabs {
		docTabs = append(docTabs, entry)
	}
	h.docTabs = nil
	h.mu.Unlock()

	if len(panelTabs) > 0 && h.runtime != nil {
		if root := h.runtime.localRuntime(); root != nil && root.App != nil {
			for _, tab := range panelTabs {
				root.App.CloseModulePanelTab(tab)
			}
		}
	}
	for _, entry := range docTabs {
		entry.close()
	}

	if netUnsub != nil {
		netUnsub()
	}
	for _, unsub := range clientUnsubs {
		unsub()
	}
	for _, entry := range watches {
		entry.close()
	}
}

func (h *windowViewHost) syncState(initial bool) {
	root := h.runtime.localRuntime()
	locale := root.packageLocale()
	next := make(map[protocol.NodeID]syncedNodeEntry)

	readCreds := func(owner *Runtime, prev syncedNodeEntry) (map[protocol.CredentialID]protocol.Credential, string) {
		if owner == nil || owner.authorizations == nil || owner.authorizations.credentialKey == "" || owner.authorizations.credentials == nil {
			return nil, ""
		}
		key := owner.authorizations.credentialKey
		if prev.credentials != nil && prev.credKey == key && len(prev.credentials) == len(owner.authorizations.credentials) {
			return prev.credentials, key
		}
		return maps.Clone(owner.authorizations.credentials), key
	}

	h.mu.Lock()
	prevNodes := h.syncedNodes
	previousNames := h.rememberedNames
	refreshNames := !h.synced || h.namesRevision != root.hostNamesRevision || h.namesPrefs != root.prefsRevision
	h.mu.Unlock()

	for _, entry := range root.canonicalHosts() {
		if entry.ID == (protocol.NodeID{}) {
			continue
		}
		prev := prevNodes[entry.ID]
		creds, credKey := readCreds(entry.Owner, prev)
		label := entry.NameKey
		if entry.Local || label == localHostNameKey {
			label = i18n.In(locale, localHostNameKey)
		}
		var opts []kit.ModelOption
		var provRev uint64
		var presetCount int
		if entry.Client != nil {
			provRev = entry.Client.ProviderRevision()
			if entry.Owner != nil {
				presetCount = len(entry.Owner.providerPresets) + len(entry.Owner.providerBrands)
			}
			if prev.client == entry.Client && prev.providerRev == provRev && prev.presetCount == presetCount && prev.modelOptions != nil {
				opts = prev.modelOptions
			} else if entry.Owner != nil {
				opts = entry.Owner.modelOptions()
			} else {
				opts = snapshotModelOptions(entry.Client.Snapshot())
			}
		}
		next[entry.ID] = syncedNodeEntry{
			id:             entry.ID,
			client:         entry.Client,
			label:          label,
			local:          entry.Local,
			projectSources: entry.ProjectSources,
			tools:          entry.Tools,
			snapTools:      entry.SnapTools,
			canClone:       entry.CanClone,
			snapRev:        entry.SnapRev,
			hasSnap:        entry.HasSnap,
			credentials:    creds,
			credKey:        credKey,
			modelOptions:   opts,
			providerRev:    provRev,
			presetCount:    presetCount,
		}
	}
	// The directory includes all historical devices. Rebuild only when the
	// live hosts or shared profile change, outside the lock used by NodeLabel.
	var remembered map[protocol.NodeID]string
	if refreshNames {
		remembered = root.rememberedHostNames()
	}
	namesChanged := refreshNames && !maps.Equal(previousNames, remembered)
	network := root.network

	demoOn := root.App != nil && root.App.DemoOn()
	var demoUsage *preview.Usage
	if root.App != nil {
		demoUsage = root.App.DemoUsage()
	}

	var staleUnsubs []func()
	changed := false

	h.mu.Lock()
	if !h.closed {
		if h.locale != locale {
			h.locale = locale
			changed = true
		}
		if h.demoOn != demoOn || h.demoUsage != demoUsage {
			h.demoOn = demoOn
			h.demoUsage = demoUsage
			h.demoRevision++
			changed = true
		}
		if len(h.syncedNodes) != len(next) {
			changed = true
		} else {
			for id, entry := range next {
				prev, ok := h.syncedNodes[id]
				if !ok || prev.client != entry.client || prev.label != entry.label || prev.credKey != entry.credKey ||
					prev.canClone != entry.canClone || !slices.Equal(prev.projectSources, entry.projectSources) || !hostToolsEqual(prev.tools, entry.tools) {
					changed = true
					break
				}
			}
		}
		h.namesRevision, h.namesPrefs = root.hostNamesRevision, root.prefsRevision
		if namesChanged {
			h.rememberedNames = remembered
			changed = true
		}
		h.syncedNodes = next
		h.network = network
		h.synced = true
		if len(h.changeSubs) > 0 {
			staleUnsubs = h.syncSubscriptionsLocked()
		}
	}
	h.mu.Unlock()

	for _, unsub := range staleUnsubs {
		unsub()
	}
	if changed && !initial {
		h.notifyChange()
	}
}

func (h *windowViewHost) syncSubscriptionsLocked() []func() {
	var stale []func()
	if h.closed || len(h.changeSubs) == 0 {
		if h.netUnsub != nil {
			stale = append(stale, h.netUnsub)
			h.netUnsub = nil
			h.observedNet = nil
		}
		for c, unsub := range h.clientUnsubs {
			stale = append(stale, unsub)
			delete(h.clientUnsubs, c)
		}
		return stale
	}
	if h.clientUnsubs == nil {
		h.clientUnsubs = make(map[*client.Client]func())
	}
	desired := map[*client.Client]struct{}{
		h.runtime.localRuntime().controller: {},
	}
	for _, entry := range h.syncedNodes {
		if entry.client != nil {
			desired[entry.client] = struct{}{}
		}
	}
	if h.network != nil {
		for _, peer := range h.network.snapshot() {
			if peer.controller != nil {
				desired[peer.controller] = struct{}{}
			}
		}
	}
	for c, unsub := range h.clientUnsubs {
		if _, ok := desired[c]; !ok {
			stale = append(stale, unsub)
			delete(h.clientUnsubs, c)
		}
	}
	for c := range desired {
		if _, ok := h.clientUnsubs[c]; !ok {
			h.clientUnsubs[c] = c.OnChange(h.notifyChange)
		}
	}
	if h.observedNet != h.network {
		if h.netUnsub != nil {
			stale = append(stale, h.netUnsub)
			h.netUnsub = nil
		}
		h.observedNet = h.network
		if h.network != nil {
			h.netUnsub = h.network.onChange(h.notifyChange)
		}
	}
	return stale
}

func (h *windowViewHost) notifyChange() {
	h.mu.Lock()
	if h.closed || len(h.changeSubs) == 0 {
		h.mu.Unlock()
		return
	}
	callbacks := make([]func(), 0, len(h.changeSubs))
	for _, fn := range h.changeSubs {
		callbacks = append(callbacks, fn)
	}
	h.mu.Unlock()
	for _, fn := range callbacks {
		fn()
	}
}

func (h *windowViewHost) onChange(callback func()) func() {
	if callback == nil || !h.open() {
		return func() {}
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return func() {}
	}
	if h.changeSubs == nil {
		h.changeSubs = make(map[uint64]func())
	}
	h.nextSubID++
	id := h.nextSubID
	h.changeSubs[id] = callback
	stale := h.syncSubscriptionsLocked()
	h.mu.Unlock()
	for _, unsub := range stale {
		unsub()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.changeSubs, id)
			var release []func()
			if len(h.changeSubs) == 0 {
				release = h.syncSubscriptionsLocked()
			}
			h.mu.Unlock()
			for _, unsub := range release {
				unsub()
			}
		})
	}
}

func (h *windowViewHost) activeLocale() string {
	h.mu.Lock()
	locale := h.locale
	h.mu.Unlock()
	if locale == "" {
		return "en"
	}
	return locale
}

func (h *windowViewHost) nodeAvailability(id protocol.NodeID) view.NodeAvailability {
	result := view.NodeAvailability{Label: h.nodeLabel(id)}
	root := h.runtime.localRuntime()
	if id == root.controller.Target() || id == (protocol.NodeID{}) {
		result.Online = root.controller.Connected()
		return result
	}
	h.mu.Lock()
	network := h.network
	h.mu.Unlock()
	if network != nil {
		network.mu.Lock()
		label, removed := network.removedNames[id]
		network.mu.Unlock()
		if removed {
			result.Removed = true
			if label != "" {
				result.Label = label
			}
			return result
		}
	}
	entry, ok := h.entryFor(id)
	result.Online = ok && entry.client != nil && entry.client.Connected()
	return result
}

func (h *windowViewHost) nodeLabel(node protocol.NodeID) string {
	root := h.runtime.localRuntime()
	localID := root.controller.Target()
	h.mu.Lock()
	locale := h.locale
	entry, hasSynced := h.syncedNodes[node]
	remembered := h.rememberedNames[node]
	network := h.network
	h.mu.Unlock()
	if locale == "" {
		locale = "en"
	}
	if node == (protocol.NodeID{}) || node == localID {
		return i18n.In(locale, localHostNameKey)
	}
	if hasSynced && entry.label != "" {
		return entry.label
	}
	if network != nil {
		for _, peer := range network.snapshot() {
			if peer.address.ID == node {
				return peerDisplayName(peer)
			}
		}
	}
	if remembered != "" {
		return remembered
	}
	return shortNodeID(node.String())
}

func (h *windowViewHost) currentEntries() []syncedNodeEntry {
	root := h.runtime.localRuntime()
	localID := root.controller.Target()
	byID := make(map[protocol.NodeID]syncedNodeEntry)

	h.mu.Lock()
	locale := h.locale
	for id, entry := range h.syncedNodes {
		byID[id] = entry
	}
	// syncState publishes immutable snapshots. Retain this one while
	// resolving peer labels without copying the entire device history.
	remembered := h.rememberedNames
	network := h.network
	h.mu.Unlock()
	if locale == "" {
		locale = "en"
	}

	if _, ok := byID[localID]; !ok {
		byID[localID] = syncedNodeEntry{
			id:     localID,
			client: root.controller,
			label:  i18n.In(locale, localHostNameKey),
			local:  true,
		}
	}
	if network != nil {
		for _, peer := range network.snapshot() {
			if peer.controller == nil || peer.address.ID == localID {
				continue
			}
			entry := byID[peer.address.ID]
			entry.id = peer.address.ID
			entry.client = peer.controller
			if entry.label == "" || entry.label == shortNodeID(peer.address.ID.String()) {
				label := peerDisplayName(peer)
				if label == shortNodeID(peer.address.ID.String()) && remembered[peer.address.ID] != "" {
					label = remembered[peer.address.ID]
				}
				entry.label = label
			}
			entry.local = false
			byID[peer.address.ID] = entry
		}
	}

	entries := make([]syncedNodeEntry, 0, len(byID))
	for _, entry := range byID {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(left, right syncedNodeEntry) int {
		if left.local != right.local {
			if left.local {
				return -1
			}
			return 1
		}
		return bytes.Compare(left.id[:], right.id[:])
	})
	return entries
}

func (h *windowViewHost) entryFor(node protocol.NodeID) (syncedNodeEntry, bool) {
	root := h.runtime.localRuntime()
	localID := root.controller.Target()
	if node == (protocol.NodeID{}) || node == localID {
		h.mu.Lock()
		entry, ok := h.syncedNodes[localID]
		locale := h.locale
		h.mu.Unlock()
		if ok {
			return entry, true
		}
		if locale == "" {
			locale = "en"
		}
		return syncedNodeEntry{id: localID, client: root.controller, label: i18n.In(locale, localHostNameKey), local: true}, true
	}
	h.mu.Lock()
	entry, ok := h.syncedNodes[node]
	remembered := h.rememberedNames[node]
	network := h.network
	h.mu.Unlock()
	if ok && entry.client != nil {
		return entry, true
	}
	if network != nil {
		for _, peer := range network.snapshot() {
			if peer.address.ID == node && peer.controller != nil {
				label := peerDisplayName(peer)
				if label == shortNodeID(node.String()) && remembered != "" {
					label = remembered
				}
				return syncedNodeEntry{id: node, client: peer.controller, label: label}, true
			}
		}
	}
	return syncedNodeEntry{}, false
}

func (h *windowViewHost) nodes() []view.NodeInfo {
	if !h.open() {
		return nil
	}
	entries := h.currentEntries()
	out := make([]view.NodeInfo, 0, len(entries))
	for _, entry := range entries {
		sources := slices.Clone(entry.projectSources)
		tools := protocol.CloneHostTools(entry.tools)
		canClone := entry.canClone
		if entry.client != nil && (!entry.hasSnap || entry.snapRev != entry.client.Revision()) {
			var snapTools []protocol.HostTool
			sources, snapTools, _ = entry.client.HostCapabilities()
			if !entry.hasSnap || !hostToolsEqual(snapTools, entry.snapTools) {
				tools = snapTools
			}
			canClone = hostCanClone(sources, tools)
		}
		out = append(out, view.NodeInfo{
			ID:             entry.id,
			Label:          entry.label,
			Connected:      entry.client != nil && entry.client.Connected(),
			Local:          entry.local,
			ProjectSources: sources,
			Tools:          tools,
			CanClone:       canClone,
		})
	}
	return out
}

func (h *windowViewHost) modelOptions(node protocol.NodeID) []kit.ModelOption {
	if !h.open() {
		return nil
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return nil
	}
	if entry.modelOptions != nil && entry.providerRev == entry.client.ProviderRevision() {
		return cloneModelOptions(entry.modelOptions)
	}
	return snapshotModelOptions(entry.client.Snapshot())
}

func cloneModelOptions(options []kit.ModelOption) []kit.ModelOption {
	out := make([]kit.ModelOption, len(options))
	for i, opt := range options {
		opt.Efforts = slices.Clone(opt.Efforts)
		out[i] = opt
	}
	return out
}

func (h *windowViewHost) prepareOn(node protocol.NodeID, command protocol.Command) (protocol.Request, error) {
	if !h.open() {
		return protocol.Request{}, context.Canceled
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return protocol.Request{}, fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	return entry.client.Prepare(command), nil
}

func (h *windowViewHost) executeOn(ctx context.Context, node protocol.NodeID, request protocol.Request) (protocol.Output, error) {
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return protocol.Output{}, fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	return windowRequestOn(h, entry.client, ctx, request, entry.client.Execute)
}

func (h *windowViewHost) settleOn(ctx context.Context, node protocol.NodeID, request protocol.Request) (protocol.Output, error) {
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return protocol.Output{}, fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	return windowRequestOn(h, entry.client, ctx, request, entry.client.Settle)
}

func (h *windowViewHost) resolveOn(ctx context.Context, node protocol.NodeID, request protocol.Request) (view.Receipt, error) {
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return view.Receipt{}, fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	result, err := windowRequestOn(h, entry.client, ctx, request, entry.client.Resolve)
	if err != nil {
		return view.Receipt{}, err
	}
	return receiptFromResolution(result)
}

func (h *windowViewHost) outcomeOn(ctx context.Context, node protocol.NodeID, request protocol.Request) (protocol.RequestOutcome, error) {
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return protocol.RequestOutcome{}, fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	return windowRequestOn(h, entry.client, ctx, request, entry.client.Outcome)
}

func (h *windowViewHost) snapshot(node protocol.NodeID) (*protocol.Snapshot, bool) {
	if !h.open() {
		return nil, false
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return nil, false
	}
	snap, _ := entry.client.ReadSnapshot()
	return &snap, true
}

func (h *windowViewHost) sessionExists(node protocol.NodeID, id protocol.SessionID) (bool, bool) {
	if !h.open() {
		return false, false
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return false, false
	}
	return entry.client.SessionExists(id)
}

func (h *windowViewHost) providerAccount(node protocol.NodeID, provider protocol.ProviderID) (view.ProviderAccount, bool) {
	if !h.open() {
		return view.ProviderAccount{}, false
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil {
		return view.ProviderAccount{}, false
	}
	auth, rev, id, hasCred, pluginPkg, pluginProv, ok := entry.client.ProviderAccountInfo(provider)
	if !ok {
		return view.ProviderAccount{}, false
	}
	account := view.ProviderAccount{
		Authentication:   auth,
		ProviderRevision: rev,
		Credential:       id,
		Brand:            providerAccountBrand(auth, pluginPkg, pluginProv),
		PluginPackage:    pluginPkg,
		PluginProvider:   pluginProv,
	}
	if !hasCred {
		if pluginPkg != "" || pluginProv != "" {
			account.CredentialKnown = true
			return account, true
		}
		return view.ProviderAccount{}, false
	}
	if entry.credentials != nil {
		credential, exists := entry.credentials[id]
		if !exists || credential.Revoked || credential.Provider != provider {
			return view.ProviderAccount{}, false
		}
		account.CredentialKnown = true
		account.CredentialRevision = credential.Revision
		if credential.AccountLabel != nil {
			account.AccountLabel = strings.TrimSpace(*credential.AccountLabel)
		}
	}
	return account, true
}

func providerAccountBrand(auth protocol.Authentication, pluginPkg, pluginProv string) string {
	switch auth {
	case protocol.AuthenticationChatGpt, protocol.AuthenticationChatGptOAuth:
		return "openai"
	case protocol.AuthenticationClaudeOAuth:
		return "anthropic"
	}
	for _, candidate := range []string{pluginProv, pluginPkg} {
		s := strings.ToLower(strings.TrimSpace(candidate))
		switch {
		case strings.Contains(s, "gemini"):
			return "gemini"
		case strings.Contains(s, "claude"), strings.Contains(s, "anthropic"):
			return "anthropic"
		case strings.Contains(s, "openai"), strings.Contains(s, "chatgpt"), strings.Contains(s, "codex"):
			return "openai"
		case strings.Contains(s, "copilot"):
			return "githubcopilot"
		case s != "":
			return s
		}
	}
	return ""
}

func (h *windowViewHost) credentials(node protocol.NodeID) map[protocol.CredentialID]protocol.Credential {
	if !h.open() {
		return nil
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.credentials == nil {
		return nil
	}
	return maps.Clone(entry.credentials)
}

func (h *windowViewHost) openSession(node protocol.NodeID, id protocol.SessionID) {
	if !h.open() {
		return
	}
	h.post(func(_ *ui.Context) {
		root := h.runtime.localRuntime()
		root.pendingSession, root.pendingSessionNode = "", ""
		if node == (protocol.NodeID{}) {
			node = root.controller.Target()
		}
		if id == (protocol.SessionID{}) {
			root.openDraftOn(node.String())
			return
		}
		exists, known := h.sessionExists(node, id)
		if known && !exists {
			root.openFreshDraft(node.String(), nil, "")
			return
		}
		root.project()
		missing := !known && root.App.Data.FindOn(node.String(), id.String()) == nil
		root.App.OpenConversationOn(node.String(), id.String())
		if missing && root.App.Page == shell.ConversationPage {
			root.pendingSession, root.pendingSessionNode, root.pendingSelected = id.String(), node.String(), root.App.Sidebar.Selected
			if root.App.Data.FindOn(node.String(), id.String()) != nil {
				root.selectPendingSession()
			}
		}
	})
}

func (h *windowViewHost) openDraftAt(node protocol.NodeID, project protocol.ProjectID, worktree protocol.WorktreeID) {
	if !h.open() {
		return
	}
	h.post(func(_ *ui.Context) {
		root := h.runtime.localRuntime()
		root.pendingSession, root.pendingSessionNode = "", ""
		if node == (protocol.NodeID{}) {
			node = h.runtime.controller.Target()
		}
		if owner := root.runtimeFor(node.String()); owner != nil {
			p, path := owner.draftLocation(project, worktree)
			owner.openFreshDraft(node.String(), p, path)
		}
	})
}

func (h *windowViewHost) htmlView(c *ui.Context, key, html string) bool {
	if !h.open() {
		return false
	}
	return h.runtime.localRuntime().documentView(c, documentSource{content: protocol.ArtifactContent{Html: html}, page: "html-view:" + key})
}

func (h *windowViewHost) documentView(c *ui.Context, key, name string, data []byte) bool {
	if !h.open() || len(data) == 0 || len(data) > fileview.DocumentLimit {
		return false
	}
	root := h.runtime.localRuntime()
	id := "doc-view:" + key
	return root.richDocumentView(c, richDocumentSource{
		id:     id,
		name:   name,
		digest: cachedRichDocumentDigest(root.browser, id, data),
		data:   data,
	})
}

func (h *windowViewHost) openPage(target string) {
	if !h.open() {
		return
	}
	h.post(func(*ui.Context) {
		if root := h.runtime.localRuntime(); root.App != nil {
			root.App.OpenPage(target)
		}
	})
}

func (h *windowViewHost) revealDetails() {
	if !h.open() {
		return
	}
	h.post(func(*ui.Context) {
		root := h.runtime.localRuntime()
		if root.App != nil {
			root.App.RevealDetails()
		}
	})
}

func modulePanelTabKey(kind, key string) panel.Tab {
	return panel.Tab{Kind: panel.Kind("module:" + kind), ID: key}
}

func (h *windowViewHost) openPanelTab(spec view.PanelTabSpec) bool {
	if !h.open() || strings.TrimSpace(spec.Kind) == "" || strings.TrimSpace(spec.Key) == "" {
		return false
	}
	root := h.runtime.localRuntime()
	if root == nil || root.App == nil {
		return false
	}
	tab := modulePanelTabKey(spec.Kind, spec.Key)
	seq := h.trackPanelTab(tab)
	ok := h.post(func(*ui.Context) {
		h.mountModulePanelTab(tab, seq, spec)
	})
	if !ok {
		h.untrackPanelTab(tab, seq)
	}
	return ok
}

func (h *windowViewHost) openPanelTabOnUI(spec view.PanelTabSpec) {
	if !h.open() || strings.TrimSpace(spec.Kind) == "" || strings.TrimSpace(spec.Key) == "" {
		return
	}
	tab := modulePanelTabKey(spec.Kind, spec.Key)
	seq := h.trackPanelTab(tab)
	h.mountModulePanelTab(tab, seq, spec)
}

func (h *windowViewHost) trackPanelTab(tab panel.Tab) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.panelTabs == nil {
		h.panelTabs = map[panel.Tab]uint64{}
	}
	h.panelTabSeq++
	seq := h.panelTabSeq
	h.panelTabs[tab] = seq
	return seq
}

func (h *windowViewHost) untrackPanelTab(tab panel.Tab, seq uint64) {
	h.mu.Lock()
	if h.panelTabs[tab] == seq {
		delete(h.panelTabs, tab)
	}
	h.mu.Unlock()
}

func (h *windowViewHost) mountModulePanelTab(tab panel.Tab, seq uint64, spec view.PanelTabSpec) {
	root := h.runtime.localRuntime()
	if root == nil || root.App == nil {
		h.untrackPanelTab(tab, seq)
		return
	}
	onClose := spec.OnClose
	root.App.OpenModulePanelTab(tab, panel.ModuleTab{
		OwnsInset: spec.OwnsInset,
		Title:     spec.Title,
		TitleFunc: spec.TitleFunc,
		Icon:      spec.Icon,
		Busy:      spec.Busy,
		BusyFunc:  spec.BusyFunc,
		Render:    spec.Render,
		OnClose: func() {
			h.untrackPanelTab(tab, seq)
			if onClose != nil {
				onClose()
			}
		},
	})
}

func (h *windowViewHost) updatePanelTab(spec view.PanelTabSpec) bool {
	if !h.open() || strings.TrimSpace(spec.Kind) == "" || strings.TrimSpace(spec.Key) == "" {
		return false
	}
	root := h.runtime.localRuntime()
	if root == nil || root.App == nil {
		return false
	}
	tab := modulePanelTabKey(spec.Kind, spec.Key)
	h.mu.Lock()
	seq, tracked := h.panelTabs[tab]
	h.mu.Unlock()
	if !tracked {
		return false
	}
	onClose := spec.OnClose
	return h.post(func(*ui.Context) {
		root := h.runtime.localRuntime()
		if root == nil || root.App == nil {
			return
		}
		root.App.Panel.UpdateModuleTab(tab, panel.ModuleTab{
			OwnsInset: spec.OwnsInset,
			Title:     spec.Title,
			TitleFunc: spec.TitleFunc,
			Icon:      spec.Icon,
			Busy:      spec.Busy,
			BusyFunc:  spec.BusyFunc,
			Render:    spec.Render,
			OnClose: func() {
				h.mu.Lock()
				if h.panelTabs[tab] == seq {
					delete(h.panelTabs, tab)
				}
				h.mu.Unlock()
				if onClose != nil {
					onClose()
				}
			},
		})
	})
}

func (h *windowViewHost) closePanelTab(kind, key string) bool {
	if !h.open() || strings.TrimSpace(kind) == "" || strings.TrimSpace(key) == "" {
		return false
	}
	root := h.runtime.localRuntime()
	if root == nil || root.App == nil {
		return false
	}
	tab := modulePanelTabKey(kind, key)
	h.mu.Lock()
	_, tracked := h.panelTabs[tab]
	delete(h.panelTabs, tab)
	h.mu.Unlock()
	if !tracked {
		return false
	}
	return h.post(func(*ui.Context) {
		root := h.runtime.localRuntime()
		if root == nil || root.App == nil {
			return
		}
		root.App.CloseModulePanelTab(tab)
	})
}

const moduleMessageDraft = "\x00module-message"

func moduleReferenceKind(kind string) (composer.ReferenceKind, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "role", "agent":
		return composer.Agent, true
	case "team":
		return composer.TeamReference, true
	case "project":
		return composer.ProjectReference, true
	case "entity":
		return composer.Entity, true
	case "session":
		return composer.Session, true
	default:
		return 0, false
	}
}

func resolveModuleMessageReference(owner *Runtime, sessionID string, ref view.MessageReference) (composer.Reference, bool) {
	kind, ok := moduleReferenceKind(ref.Kind)
	rawID := strings.TrimSpace(ref.ID)
	if !ok || rawID == "" {
		return composer.Reference{}, false
	}
	label := ref.Label
	switch kind {
	case composer.Agent:
		lookup := rawID
		if stripped, cut := strings.CutPrefix(lookup, "role:"); cut {
			lookup = stripped
		} else if stripped, cut := strings.CutPrefix(lookup, "agent:"); cut {
			lookup = stripped
		}
		var matched *protocol.RoleProfile
		snapshot := owner.snapshot()
		for i := range snapshot.Roles {
			role := &snapshot.Roles[i]
			if role.ID.String() == rawID || role.ID.String() == lookup {
				matched = role
				break
			}
		}
		if matched == nil {
			if sess, exists := owner.session(sessionID); exists {
				for i := range sess.Roles.Profiles {
					role := &sess.Roles.Profiles[i]
					if role.ID.String() == rawID || role.ID.String() == lookup {
						matched = role
						break
					}
				}
			}
		}
		if matched == nil {
			return composer.Reference{}, false
		}
		encoded, err := json.Marshal(protocol.RoleReference{ID: matched.ID, Revision: matched.Revision})
		if err != nil {
			return composer.Reference{}, false
		}
		if label == "" {
			label = matched.Name
			if label == "" {
				label = matched.ID.String()
			}
		}
		return composer.Reference{
			Kind:   composer.Agent,
			ID:     matched.ID.String(),
			Label:  label,
			Insert: string(encoded),
		}, true
	case composer.TeamReference:
		lookup := strings.TrimPrefix(rawID, "team:")
		var teamRef protocol.TeamReference
		var teamName string
		found := false
		snapshot := owner.snapshot()
		for i := range snapshot.Teams {
			team := &snapshot.Teams[i]
			if team.ID.String() == rawID || team.ID.String() == lookup {
				teamRef = protocol.TeamReference{ID: team.ID, Revision: team.Revision}
				teamName = team.Name
				found = true
				break
			}
		}
		if !found {
			if sess, exists := owner.session(sessionID); exists && sess.Roles.Team != nil {
				if sess.Roles.Team.ID.String() == rawID || sess.Roles.Team.ID.String() == lookup {
					teamRef = *sess.Roles.Team
					found = true
				}
			}
		}
		if !found {
			return composer.Reference{}, false
		}
		encoded, err := json.Marshal(teamRef)
		if err != nil {
			return composer.Reference{}, false
		}
		if label == "" {
			label = teamName
			if label == "" {
				label = teamRef.ID.String()
			}
		}
		return composer.Reference{
			Kind:   composer.TeamReference,
			ID:     teamRef.ID.String(),
			Label:  label,
			Insert: string(encoded),
		}, true
	case composer.Entity:
		var payload protocol.ConversationReferenceTargetEntityPayload
		id := rawID
		if strings.HasPrefix(rawID, "{") && json.Unmarshal([]byte(rawID), &payload) == nil &&
			strings.TrimSpace(payload.Type) != "" && strings.TrimSpace(payload.ID) != "" {
			id = payload.Type + ":" + payload.ID
		} else if typ, entID, cut := strings.Cut(rawID, ":"); cut && strings.TrimSpace(typ) != "" && strings.TrimSpace(entID) != "" {
			payload = protocol.ConversationReferenceTargetEntityPayload{
				Type: strings.TrimSpace(typ),
				ID:   strings.TrimSpace(entID),
			}
			id = payload.Type + ":" + payload.ID
		} else {
			payload = protocol.ConversationReferenceTargetEntityPayload{
				Type: "entity",
				ID:   rawID,
			}
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return composer.Reference{}, false
		}
		if label == "" {
			label = id
		}
		return composer.Reference{
			Kind:   composer.Entity,
			ID:     id,
			Label:  label,
			Insert: string(encoded),
		}, true
	case composer.ProjectReference:
		id := strings.TrimPrefix(rawID, "project:")
		if label == "" {
			label = id
		}
		return composer.Reference{Kind: composer.ProjectReference, ID: id, Label: label}, true
	case composer.Session:
		id := strings.TrimPrefix(rawID, "session:")
		if label == "" {
			label = id
		}
		return composer.Reference{Kind: composer.Session, ID: id, Label: label}, true
	default:
		return composer.Reference{}, false
	}
}

func (h *windowViewHost) sendMessage(node protocol.NodeID, session protocol.SessionID, req view.SendMessageRequest) bool {
	return h.queueMessage(node, session, req, nil)
}

func (h *windowViewHost) queueMessage(node protocol.NodeID, session protocol.SessionID, req view.SendMessageRequest, mount *windowDockedConversation) bool {
	if !h.open() || session == (protocol.SessionID{}) || strings.TrimSpace(req.Text) == "" {
		return false
	}
	return h.post(func(c *ui.Context) {
		root := h.runtime.localRuntime()
		if root == nil || root.App == nil {
			if req.OnSettled != nil {
				req.OnSettled(false)
			}
			return
		}
		target := root
		if node != (protocol.NodeID{}) && node != root.controller.Target() {
			target = root.runtimeFor(node.String())
		}
		if target == nil || target.controller == nil {
			if req.OnSettled != nil {
				req.OnSettled(false)
			}
			return
		}
		root.project()
		targetNode := target.controller.Target().String()
		// Resolve's by-ID fallback is for restoring layouts, never for sends.
		cv := root.App.Data.FindOn(targetNode, session.String())
		current, present := target.session(session.String())
		if cv == nil || cv.Session.ReadOnly || !present || current.Archived && (mount == nil || !mount.matchesWritableHistory(current)) || delegated(current) || !target.controller.Connected() ||
			mount != nil && (!mount.canReply(session) || mount.runtime != target) ||
			node != (protocol.NodeID{}) && target.controller.Target() != node {
			if req.OnSettled != nil {
				req.OnSettled(false)
			}
			return
		}
		comp := root.App.ComposerOn(targetNode, cv.ID)
		owner := target
		if !owner.composerInitialized[cv.ID] {
			owner.applyComposer(comp, current.Config)
			owner.applyTeamComposer(comp, current, owner.models())
			if isDiscussionOnlySession(current) {
				comp.Mode, comp.Permission = composer.Code, composer.AskFirst
			}
			owner.composerObserved[cv.ID] = owner.composerKey(comp)
			owner.composerRevisions[cv.ID] = current.Revision
			owner.composerInitialized[cv.ID] = true
		}
		if comp.Model == "" {
			owner.defaultComposer(comp)
		}
		actions := &conversationActions{r: owner, c: c, cv: cv, comp: comp, settled: req.OnSettled, extraContext: req.Context}
		if mount != nil {
			actions.mounted, actions.hideModeControls = mount, mount.spec.HideModeControls
			if mount.spec.Draft != nil {
				actions.fixedRole = mount.spec.Draft.Role
			}
			// A config or team save may finish after the mount changed sessions.
			actions.admitSubmission = func() bool { return mount.canReply(session) && mount.runtime == owner }
		}
		message := comp.Reply(owner.models(), req.Text)
		for _, ref := range req.References {
			if resolved, ok := resolveModuleMessageReference(owner, cv.ID, ref); ok {
				message.References = append(message.References, resolved)
			}
		}
		_, running := actions.activeRun()
		actions.submit(message, false, running, moduleMessageDraft)
	})
}

func (h *windowViewHost) fillSessionDraft(node protocol.NodeID, session protocol.SessionID, text string) bool {
	if !h.open() || session == (protocol.SessionID{}) {
		return false
	}
	root := h.runtime.localRuntime()
	if root == nil || root.App == nil {
		return false
	}
	target := root
	if node != (protocol.NodeID{}) && node != root.controller.Target() {
		target = root.runtimeFor(node.String())
	}
	if target == nil || target.controller == nil || !target.controller.Connected() {
		return false
	}
	sess, ok := target.session(session.String())
	if !ok || sess.Archived {
		return false
	}
	comp := root.App.ComposerOn(target.controller.Target().String(), session.String())
	if !comp.FillPrompt(text) {
		return false
	}
	root.wake()
	return true
}

func (h *windowViewHost) usageSample() (*view.UsageSample, bool) {
	if !h.open() {
		return nil, false
	}
	h.mu.Lock()
	ledger, rev := h.demoUsage, h.demoRevision
	h.mu.Unlock()
	if ledger == nil {
		return nil, false
	}
	return &view.UsageSample{
		Revision:  rev,
		Report:    ledger.Report,
		Inventory: ledger.Inventory,
	}, true
}

func (h *windowViewHost) usageServices() *view.UsageServices {
	return &view.UsageServices{
		Sources:       h.usageSources,
		WatchOverview: h.watchUsageOverview,
		ReadUsage:     h.readUsage,
		Inventory:     h.usageInventory,
		Sample:        h.usageSample,
	}
}

func (h *windowViewHost) usageSources() []view.UsageSource {
	if !h.open() {
		return nil
	}
	localID := h.runtime.localRuntime().controller.Target()
	if _, demo := h.usageSample(); demo {
		return []view.UsageSource{{ID: localID, Label: h.nodeLabel(localID), Local: true}}
	}
	entries := h.currentEntries()
	sources := make([]view.UsageSource, 0, len(entries))
	for _, entry := range entries {
		if entry.client == nil {
			continue
		}
		sources = append(sources, view.UsageSource{
			ID:    entry.id,
			Label: entry.label,
			Local: entry.local,
		})
	}
	return sources
}

func (h *windowViewHost) usageInventory(target protocol.NodeID) (view.UsageInventory, bool) {
	if !h.open() {
		return view.UsageInventory{}, false
	}
	localID := h.runtime.localRuntime().controller.Target()
	if sample, demo := h.usageSample(); demo {
		if target != (protocol.NodeID{}) && target != localID {
			return view.UsageInventory{}, false
		}
		projects, providers := sample.Inventory()
		return view.UsageInventory{
			Node:      localID,
			Label:     h.nodeLabel(localID),
			Projects:  projects,
			Providers: providers,
		}, true
	}
	entry, ok := h.entryFor(target)
	if !ok || entry.client == nil {
		return view.UsageInventory{}, false
	}
	snap := entry.client.Snapshot()
	return view.UsageInventory{
		Node:      snap.Node,
		Label:     entry.label,
		Projects:  snap.Projects,
		Providers: snap.Providers,
	}, true
}

func (h *windowViewHost) readUsage(ctx context.Context, target protocol.NodeID, query protocol.UsageQuery) (protocol.UsageReport, error) {
	if !h.open() {
		return protocol.UsageReport{}, context.Canceled
	}
	localID := h.runtime.localRuntime().controller.Target()
	if sample, demo := h.usageSample(); demo {
		if target != (protocol.NodeID{}) && target != localID {
			return protocol.UsageReport{}, fileActionFault(protocol.ErrorCodeUnavailable, "usage source is unavailable")
		}
		return sample.Report(localID, query)
	}
	entry, ok := h.entryFor(target)
	if !ok || entry.client == nil {
		return protocol.UsageReport{}, fileActionFault(protocol.ErrorCodeUnavailable, "usage source is unavailable")
	}
	opCtx, done := h.operationContext(ctx)
	defer done()
	if err := opCtx.Err(); err != nil {
		return protocol.UsageReport{}, err
	}
	return entry.client.ReadUsage(opCtx, query)
}

func (h *windowViewHost) watchUsageOverview(ctx context.Context, target protocol.NodeID, query protocol.UsageQuery, onUpdate func(view.UsageOverview, error)) (view.UsageWatch, error) {
	if !h.open() {
		return view.UsageWatch{}, context.Canceled
	}
	if onUpdate == nil {
		return view.UsageWatch{}, fileActionFault(protocol.ErrorCodeInvalidRequest, "usage overview callback is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	localID := h.runtime.localRuntime().controller.Target()
	if sample, demo := h.usageSample(); demo {
		if target != (protocol.NodeID{}) && target != localID {
			return view.UsageWatch{}, fileActionFault(protocol.ErrorCodeUnavailable, "usage source is unavailable")
		}
		watchCtx, cancel := h.operationContext(ctx)
		if err := watchCtx.Err(); err != nil {
			cancel()
			return view.UsageWatch{}, err
		}
		entry := &usageWatchEntry{}
		var once sync.Once
		closeFn := func() {
			once.Do(func() {
				h.untrackWatch(entry)
				cancel()
			})
		}
		entry.close = closeFn
		if !h.trackWatch(entry) {
			cancel()
			return view.UsageWatch{}, context.Canceled
		}
		emit := func() {
			if watchCtx.Err() != nil {
				return
			}
			overview := demoUsageOverview(localID, sample, query)
			if watchCtx.Err() != nil {
				return
			}
			onUpdate(overview, nil)
		}
		if !h.runtime.observe(emit) {
			closeFn()
			return view.UsageWatch{}, context.Canceled
		}
		return view.UsageWatch{
			Refresh: func(rctx context.Context) error {
				if rctx != nil && rctx.Err() != nil {
					return rctx.Err()
				}
				if watchCtx.Err() != nil {
					return watchCtx.Err()
				}
				emit()
				return nil
			},
			Close: closeFn,
		}, nil
	}

	var clients []*client.Client
	if target == (protocol.NodeID{}) {
		if len(query.Projects) != 0 || len(query.Worktrees) != 0 || len(query.Providers) != 0 {
			return view.UsageWatch{}, fileActionFault(protocol.ErrorCodeInvalidRequest, "cross-Node usage cannot filter Node-local resource identities")
		}
		for _, entry := range h.currentEntries() {
			if entry.client != nil {
				clients = append(clients, entry.client)
			}
		}
	} else {
		entry, ok := h.entryFor(target)
		if !ok || entry.client == nil {
			return view.UsageWatch{}, fileActionFault(protocol.ErrorCodeUnavailable, "usage source is unavailable")
		}
		clients = []*client.Client{entry.client}
	}
	body, err := json.Marshal(query)
	if err != nil {
		return view.UsageWatch{}, fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid usage query")
	}
	watchCtx, cancel := h.operationContext(ctx)
	if err := watchCtx.Err(); err != nil {
		cancel()
		return view.UsageWatch{}, err
	}
	observer, err := client.WatchOverview(watchCtx, clients, body)
	if err != nil {
		cancel()
		return view.UsageWatch{}, err
	}
	entry := &usageWatchEntry{}
	var once sync.Once
	closeFn := func() {
		once.Do(func() {
			h.untrackWatch(entry)
			cancel()
			_ = observer.Close()
		})
	}
	entry.close = closeFn
	if !h.trackWatch(entry) {
		closeFn()
		return view.UsageWatch{}, context.Canceled
	}
	started := h.runtime.observe(func() {
		defer closeFn()
		for {
			data, err := observer.Next(watchCtx)
			if err != nil {
				if watchCtx.Err() == nil {
					onUpdate(view.UsageOverview{}, err)
				}
				return
			}
			overview, err := decodeUsageOverview(data)
			if watchCtx.Err() != nil {
				return
			}
			onUpdate(overview, err)
		}
	})
	if !started {
		closeFn()
		return view.UsageWatch{}, context.Canceled
	}
	return view.UsageWatch{
		Refresh: func(rctx context.Context) error {
			if rctx == nil {
				rctx = watchCtx
			}
			opCtx, done := h.operationContext(rctx)
			defer done()
			if err := opCtx.Err(); err != nil {
				return err
			}
			if watchCtx.Err() != nil {
				return watchCtx.Err()
			}
			return observer.Control(opCtx, "refresh", json.RawMessage("null"))
		},
		Close: closeFn,
	}, nil
}

func (h *windowViewHost) trackWatch(entry *usageWatchEntry) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	if h.watches == nil {
		h.watches = make(map[*usageWatchEntry]struct{})
	}
	h.watches[entry] = struct{}{}
	return true
}

func (h *windowViewHost) untrackWatch(entry *usageWatchEntry) {
	h.mu.Lock()
	delete(h.watches, entry)
	h.mu.Unlock()
}

type wireUsageNodeView struct {
	Report     *protocol.UsageReport `json:"report"`
	Connected  bool                  `json:"connected"`
	Refreshing bool                  `json:"refreshing"`
	Error      *protocol.Fault       `json:"error"`
}

type wireUsageNodeSource struct {
	Node  protocol.NodeID   `json:"node"`
	Entry protocol.NodeID   `json:"entry"`
	View  wireUsageNodeView `json:"view"`
}

type wireUsageScopedGroup struct {
	Node  protocol.NodeID     `json:"node"`
	Entry protocol.NodeID     `json:"entry"`
	Group protocol.UsageGroup `json:"group"`
}

type wireUsageRequestData protocol.UsageRequest

type wireUsageScopedRequest struct {
	wireUsageRequestData
	Entry protocol.NodeID `json:"entry"`
}

type wireUsageScopedPage struct {
	Items   []wireUsageScopedRequest `json:"items"`
	HasMore bool                     `json:"has_more"`
}

type wireUsageSummary struct {
	Totals   protocol.UsageMetrics  `json:"totals"`
	Days     []protocol.UsagePoint  `json:"days"`
	Recent   []protocol.UsagePoint  `json:"recent"`
	Groups   []wireUsageScopedGroup `json:"groups"`
	Requests wireUsageScopedPage    `json:"requests"`
}

type wireUsageOverview struct {
	Sources  []wireUsageNodeSource `json:"sources"`
	Summary  *wireUsageSummary     `json:"summary"`
	Complete bool                  `json:"complete"`
	Error    *protocol.Fault       `json:"error"`
}

func decodeUsageOverview(data json.RawMessage) (view.UsageOverview, error) {
	var wire wireUsageOverview
	if err := protocol.DecodeAs(protocol.PeerData, data, &wire); err != nil {
		return view.UsageOverview{}, err
	}
	out := view.UsageOverview{
		Sources:  make([]view.UsageNodeSource, len(wire.Sources)),
		Complete: wire.Complete,
		Error:    wire.Error,
	}
	for i, src := range wire.Sources {
		out.Sources[i] = view.UsageNodeSource{
			Node:  src.Node,
			Entry: src.Entry,
			View: view.UsageNodeView{
				Report:     src.View.Report,
				Connected:  src.View.Connected,
				Refreshing: src.View.Refreshing,
				Error:      src.View.Error,
			},
		}
	}
	if wire.Summary != nil {
		groups := make([]view.UsageScopedGroup, len(wire.Summary.Groups))
		for i, group := range wire.Summary.Groups {
			groups[i] = view.UsageScopedGroup{Node: group.Node, Entry: group.Entry, Group: group.Group}
		}
		items := make([]view.UsageScopedRequest, len(wire.Summary.Requests.Items))
		for i, req := range wire.Summary.Requests.Items {
			items[i] = view.UsageScopedRequest{Request: protocol.UsageRequest(req.wireUsageRequestData), Entry: req.Entry}
		}
		out.Summary = &view.UsageSummary{
			Totals:   wire.Summary.Totals,
			Days:     wire.Summary.Days,
			Recent:   wire.Summary.Recent,
			Groups:   groups,
			Requests: view.UsageScopedPage{Items: items, HasMore: wire.Summary.Requests.HasMore},
		}
	}
	return out, nil
}

func demoUsageOverview(node protocol.NodeID, sample *view.UsageSample, query protocol.UsageQuery) view.UsageOverview {
	report, err := sample.Report(node, query)
	if err != nil {
		fault := usageErrorFault(err)
		return view.UsageOverview{
			Sources: []view.UsageNodeSource{{
				Node:  node,
				Entry: node,
				View:  view.UsageNodeView{Connected: true, Error: fault},
			}},
			Complete: false,
			Error:    fault,
		}
	}
	groups := make([]view.UsageScopedGroup, len(report.Groups))
	for i, group := range report.Groups {
		groups[i] = view.UsageScopedGroup{Node: node, Entry: node, Group: group}
	}
	items := make([]view.UsageScopedRequest, len(report.Requests.Items))
	for i, req := range report.Requests.Items {
		items[i] = view.UsageScopedRequest{Request: req, Entry: node}
	}
	return view.UsageOverview{
		Sources: []view.UsageNodeSource{{
			Node:  node,
			Entry: node,
			View:  view.UsageNodeView{Report: &report, Connected: true},
		}},
		Summary: &view.UsageSummary{
			Totals:   report.Totals,
			Days:     report.Days,
			Recent:   report.Recent,
			Groups:   groups,
			Requests: view.UsageScopedPage{Items: items, HasMore: report.Requests.HasMore},
		},
		Complete: true,
	}
}

func usageErrorFault(err error) *protocol.Fault {
	if err == nil {
		return nil
	}
	var fault *protocol.Fault
	if errors.As(err, &fault) {
		copied := *fault
		return &copied
	}
	var linkErr *link.FaultError
	if errors.As(err, &linkErr) {
		copied := linkErr.Fault
		return &copied
	}
	return &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: err.Error()}
}

func (h *windowViewHost) open() bool {
	r := h.runtime
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.closed && r.ctx.Err() == nil
}

func (h *windowViewHost) post(apply func(*ui.Context)) bool {
	r := h.runtime
	r.mu.Lock()
	if apply == nil || r.closed || r.ctx.Err() != nil {
		r.mu.Unlock()
		return false
	}
	r.queue = append(r.queue, func(c *ui.Context) {
		if h.open() {
			apply(c)
		}
	})
	r.mu.Unlock()
	r.wake()
	return true
}

func (h *windowViewHost) next(ctx context.Context, seen string) (view.Change, error) {
	controller := h.runtime.controller
	changed := make(chan struct{}, 1)
	unsubscribe := controller.OnChange(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer unsubscribe()
	for {
		if err := ctx.Err(); err != nil {
			return view.Change{}, err
		}
		if !h.open() {
			return view.Change{}, context.Canceled
		}
		connected := controller.Connected()
		cursor := strconv.FormatUint(controller.Revision(), 10) + ":" + strconv.FormatBool(connected)
		if cursor != seen {
			return view.Change{Cursor: cursor, Connected: connected}, nil
		}
		select {
		case <-ctx.Done():
			return view.Change{}, ctx.Err()
		case <-h.runtime.ctx.Done():
			return view.Change{}, h.runtime.ctx.Err()
		case <-changed:
		}
	}
}

func (h *windowViewHost) operationContext(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(h.runtime.ctx, cancel)
	if !h.open() {
		cancel()
	}
	return ctx, func() { stop(); cancel() }
}

func windowRequest[Value any](h *windowViewHost, ctx context.Context, request protocol.Request, run func(context.Context, protocol.Request) (Value, error)) (Value, error) {
	return windowRequestOn(h, h.runtime.controller, ctx, request, run)
}

func windowRequestOn[Value any](h *windowViewHost, controller *client.Client, ctx context.Context, request protocol.Request, run func(context.Context, protocol.Request) (Value, error)) (Value, error) {
	var zero Value
	// A compiled contribution uses the window's client, not a package scope
	// supplied by a template. A request must stay on the captured Node.
	if controller == nil {
		return zero, fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	h.mu.Lock()
	demo := h.demoOn
	h.mu.Unlock()
	if demo {
		return zero, fileActionFault(protocol.ErrorCodeUnavailable, "demo mode is active")
	}
	if request.Target != controller.Target() || request.Version != protocol.VERSION {
		return zero, fileActionFault(protocol.ErrorCodeWrongTarget, "request belongs to another Node or protocol version")
	}
	if request.Plugin != nil || request.ID == (protocol.RequestID{}) {
		return zero, fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid native window request")
	}
	ctx, done := h.operationContext(ctx)
	defer done()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return run(ctx, request)
}

func receiptFromResolution(result client.Resolution) (view.Receipt, error) {
	var state string
	switch result.State {
	case client.RequestPending:
		state = "pending"
	case client.RequestApplied:
		state = "applied"
	case client.RequestFailed:
		state = "failed"
	case client.RequestAbsent:
		state = "absent"
	case client.RequestUnknown:
		state = "unknown"
	case client.RequestReplayable:
		state = "replayable"
	default:
		return view.Receipt{}, fileActionFault(protocol.ErrorCodeInternal, "invalid native window receipt")
	}
	return view.Receipt{State: state, Output: result.Output, Fault: result.Fault}, nil
}

func (h *windowViewHost) resolve(ctx context.Context, request protocol.Request) (view.Receipt, error) {
	result, err := windowRequest(h, ctx, request, h.runtime.controller.Resolve)
	if err != nil {
		return view.Receipt{}, err
	}
	return receiptFromResolution(result)
}

func (h *windowViewHost) trackMount(resource nativeWindowResource) func() {
	if h.mounts == nil {
		h.mounts = make(map[*nativeWindowResource]struct{})
		h.runtime.nativeWindowResources = append(h.runtime.nativeWindowResources, nativeWindowResource{
			afterFrame: func() {
				for mount := range h.mounts {
					if mount.afterFrame != nil {
						mount.afterFrame()
					}
				}
			},
			close: func() {
				for mount := range h.mounts {
					mount.close()
				}
				clear(h.mounts)
			},
		})
	}
	h.mounts[&resource] = struct{}{}
	return func() {
		if _, exists := h.mounts[&resource]; exists {
			delete(h.mounts, &resource)
			resource.close()
		}
	}
}
