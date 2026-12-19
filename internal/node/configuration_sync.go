package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/turso"
)

var interruptedSync = errors.New("configuration sync connection was interrupted")
var syncExportFailure = &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "Desktop configuration could not be exported"}

const syncApplyFailure = "Configuration could not be applied"

type configurationSyncWorker struct {
	archives syncPackageArchives
	changed  chan struct{}
	peers    chan struct{}
	mu       sync.Mutex
	workers  map[protocol.NodeID]*syncPeerWorker
}
type syncPeerWorker struct {
	online atomic.Bool
	cancel context.CancelFunc
	pull   chan struct{}
	push   chan struct{}
	work   chan struct{}
}

func wakeSync(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
func (node *Node) startConfigurationSync() error {
	w := node.syncRuntime
	if w == nil {
		return nil
	}
	if err := node.tasks.Submit(func(context.Context) { _ = node.network.WatchPeers(node.ctx, func() { wakeSync(w.peers) }) }); err != nil {
		return err
	}
	return node.tasks.Submit(func(context.Context) { node.watchConfigurationChanges() })
}

func (node *Node) watchConfigurationChanges() {
	w := node.syncRuntime
	defer w.archives.close()
	var timer *time.Timer
	var debounce <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-node.ctx.Done():
			return
		case <-w.peers:
			node.updateSyncWorkers()
		case <-w.changed:
			if timer == nil {
				timer = time.NewTimer(2 * time.Second)
				debounce = timer.C
			}
		case <-debounce:
			timer = nil
			debounce = nil
			w.mu.Lock()
			for _, peer := range w.workers {
				wakeSync(peer.push)
			}
			w.mu.Unlock()
		}
	}
}

func (node *Node) updateSyncWorkers() {
	w := node.syncRuntime
	addresses, err := node.network.Peers(node.ctx)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	active := map[protocol.NodeID]bool{}
	for _, address := range addresses {
		_, sourceErr := node.readSyncPeer(node.ctx, address.ID, "source")
		_, executorErr := node.readSyncPeer(node.ctx, address.ID, "executor")
		if sourceErr != nil && executorErr != nil {
			continue
		}
		active[address.ID] = true
		if w.workers[address.ID] != nil {
			continue
		}
		ctx, cancel := context.WithCancel(node.ctx)
		peer := &syncPeerWorker{cancel: cancel, pull: make(chan struct{}, 1), push: make(chan struct{}, 1), work: make(chan struct{}, 1)}
		w.workers[address.ID] = peer
		if err := node.tasks.Submit(func(context.Context) { node.watchSyncPeer(ctx, address, peer) }); err != nil {
			cancel()
			delete(w.workers, address.ID)
			continue
		}
		if err := node.tasks.Submit(func(context.Context) {
			const idleInterval = 5 * time.Second
			activeInterval := 500 * time.Millisecond
			if turso.TestFastSyncEnabled() {
				activeInterval = 25 * time.Millisecond
			}
			timer := time.NewTimer(idleInterval)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-peer.work:
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
				case <-timer.C:
					if !peer.online.Load() {
						timer.Reset(idleInterval)
						continue
					}
				}
				if node.reconcileRoutedTasks(ctx, address) && peer.online.Load() {
					timer.Reset(activeInterval)
				} else {
					timer.Reset(idleInterval)
				}
			}
		}); err != nil {
			cancel()
			delete(w.workers, address.ID)
			continue
		}
		if err := node.tasks.Submit(func(context.Context) {
			connected := false
			_ = node.network.Remote(address).WatchConnection(ctx, func(info link.ConnectionInfo) {
				online := info.Route != nil
				peer.online.Store(online)
				if online && !connected {
					wakeSync(peer.pull)
					wakeSync(peer.work)
					wakeSync(peer.push)
				}
				if connected && !online {
					_ = node.recordSyncState(ctx, address.ID, "executor", protocol.ConfigurationSyncRequest{State: "pending"})
				}
				connected = online
			})
		}); err != nil {
			cancel()
			delete(w.workers, address.ID)
		}
	}
	for id, peer := range w.workers {
		if !active[id] {
			peer.cancel()
			delete(w.workers, id)
		}
	}
}

func (node *Node) watchSyncPeer(ctx context.Context, address link.EndpointAddress, worker *syncPeerWorker) {
	hour := time.NewTicker(time.Hour)
	defer hour.Stop()
	wakeSync(worker.pull)
	for {
		select {
		case <-ctx.Done():
			return
		case <-hour.C:
			wakeSync(worker.pull)
		case <-worker.pull:
			if peer, err := node.readSyncPeer(ctx, address.ID, "source"); err == nil {
				node.pullConfiguration(ctx, address, peer)
			}
		case <-worker.push:
			peer, err := node.readSyncPeer(ctx, address.ID, "executor")
			if err != nil {
				continue
			}
			reply, err := node.readSyncDocument(ctx, address.ID, false)
			if err != nil && !errors.Is(err, syncExportFailure) {
				continue
			}
			if err == nil && peer.Config == reply.Configuration && peer.Packages == reply.Plugins && peer.Status == "synced" {
				continue
			}
			_, _ = node.callSync(ctx, address, protocol.ConfigurationSyncRequest{Action: "notify", Configuration: reply.Configuration, Plugins: reply.Plugins})
		}
	}
}

func (node *Node) configurationSyncChanged(changes []protocol.Event) {
	if node.syncRuntime == nil {
		return
	}
	for _, event := range changes {
		switch event.Kind {
		case "defaults_changed", "provider_changed", "provider_removed", "model_catalog_changed", "search_settings_changed", "media_settings_changed", "compaction_settings_changed", "team_settings_changed", "role_changed", "role_removed", "team_changed", "team_removed", "plugin_changed", "plugin_removed", "memory_changed", "memory_catalog_changed", "plugin_values_changed", "credential_changed", "connections_changed":
			wakeSync(node.syncRuntime.changed)
			return
		}
	}
}

func (node *Node) readSyncPeer(ctx context.Context, id protocol.NodeID, side string) (store.ConfigurationSyncPeer, error) {
	var peer store.ConfigurationSyncPeer
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		peer, err = store.SyncPeer(ctx, db, node.ID(), id, side)
		return err
	})
	return peer, err
}

func (node *Node) callSync(ctx context.Context, address link.EndpointAddress, input protocol.ConfigurationSyncRequest) (protocol.ConfigurationSyncReply, error) {
	timeout := 30 * time.Second
	if input.Action == "document" {
		// A document can span many frames. Link bounds each frame write.
		timeout = 10 * time.Minute
	}
	op, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request := protocol.NewRequest(address.ID, protocol.Command{Kind: "configuration_sync", Data: &input})
	admit, err := node.network.Remote(address).Resource(op, protocol.ResourceCall{Request: request})
	if err != nil {
		return protocol.ConfigurationSyncReply{}, errors.Join(interruptedSync, err)
	}
	select {
	case <-op.Done():
		return protocol.ConfigurationSyncReply{}, errors.Join(interruptedSync, op.Err())
	case result, ok := <-admit.Completion:
		if !ok {
			return protocol.ConfigurationSyncReply{}, interruptedSync
		}
		if result.Fault != nil {
			switch result.Fault.Code {
			case protocol.ErrorCodeUnavailable, protocol.ErrorCodeCancelled, protocol.ErrorCodeOutcomeUnknown, protocol.ErrorCodePermissionDenied, protocol.ErrorCodeBusy:
				return protocol.ConfigurationSyncReply{}, errors.Join(interruptedSync, result.Fault)
			}
			return protocol.ConfigurationSyncReply{}, result.Fault
		}
		reply, ok := dispatchPayload[protocol.ConfigurationSyncReply](result.Output.Data)
		if !ok || result.Output.Kind != "configuration_sync" {
			return reply, errors.New("invalid configuration sync response")
		}
		return reply, nil
	}
}

func (node *Node) readSyncDocument(ctx context.Context, peer protocol.NodeID, withBody bool) (protocol.ConfigurationSyncReply, error) {
	var reply protocol.ConfigurationSyncReply
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		membership, err := store.SyncPeer(ctx, db, node.ID(), peer, "executor")
		if err != nil {
			return err
		}
		doc, err := node.exportSyncDocument(store.WithUser(ctx, membership.User), db)
		if err != nil {
			return err
		}
		reply.Configuration, reply.Plugins, err = doc.SyncFingerprints()
		if err == nil && withBody {
			reply.Document, err = json.Marshal(doc)
		}
		return err
	})
	if err != nil {
		return protocol.ConfigurationSyncReply{}, node.recordSyncExportFailure(ctx, peer)
	}
	return reply, nil
}

func (node *Node) recordSyncExportFailure(ctx context.Context, peer protocol.NodeID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	report := protocol.ConfigurationSyncRequest{State: "failed", Failure: syncExportFailure.Message}
	// Recheck the pairing in the write transaction. An unpaired caller gets
	// its admission error and cannot read or change the desktop's sync state.
	if err := node.recordSyncState(ctx, peer, "executor", report); err != nil {
		return err
	}
	return syncExportFailure
}

func (node *Node) configurationSyncResource(ctx context.Context, caller protocol.NodeID, request protocol.Request) (link.Admission, error) {
	input, ok := dispatchPayload[protocol.ConfigurationSyncRequest](request.Command.Data)
	if !ok || node.syncRuntime == nil || caller == node.ID() || request.Plugin != nil || request.Target != node.ID() || request.Version != protocol.VERSION {
		return link.Admission{}, permissionDenied()
	}
	return node.resourceReadAdmission(ctx, request, func(ctx context.Context) (protocol.Output, error) {
		reply := protocol.ConfigurationSyncReply{}
		var err error
		switch input.Action {
		case "package":
			reply, err = node.serveSyncPackage(ctx, caller, input)
		case "manifest", "document":
			if input.Action == "manifest" {
				err = node.refreshSyncCLIGrants(ctx, caller)
				if err != nil {
					err = node.recordSyncExportFailure(ctx, caller)
				}
			}
			if err == nil {
				reply, err = node.readSyncDocument(ctx, caller, input.Action == "document")
			}
		case "notify":
			_, err = node.readSyncPeer(ctx, caller, "source")
			// The desktop may need an acknowledgement after a failed export
			// even when the executor already holds the recovered fingerprint.
			if err == nil {
				w := node.syncRuntime
				w.mu.Lock()
				if worker := w.workers[caller]; worker != nil {
					wakeSync(worker.pull)
				} else {
					wakeSync(w.peers)
				}
				w.mu.Unlock()
			}
		case "report":
			err = node.recordSyncState(ctx, caller, "executor", input)
		default:
			err = errors.New("unknown configuration sync operation")
		}
		return protocol.Output{Kind: "configuration_sync", Data: reply}, err
	})
}

func (node *Node) recordSyncState(ctx context.Context, caller protocol.NodeID, side string, input protocol.ConfigurationSyncRequest) error {
	if !slices.Contains([]string{"synced", "syncing", "failed", "pending"}, input.State) || len(input.Failure) > 512 || input.Cached < 0 || len(input.Configuration) > 64 || len(input.Plugins) > 64 {
		return errors.New("invalid configuration sync report")
	}
	if input.State == "failed" {
		input.Failure = publicSyncFailure(input.Failure)
	} else {
		input.Failure = ""
	}
	changed := false
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		peer, err := store.SyncPeer(ctx, db, node.ID(), caller, side)
		if err != nil {
			return err
		}
		if input.State == "pending" && peer.Status != "syncing" {
			return nil
		}
		before := peer
		peer.Status, peer.Failure = input.State, input.Failure
		if input.State == "synced" {
			peer.Config, peer.Packages, peer.Cached = input.Configuration, input.Plugins, input.Cached
		}
		if before.Config == peer.Config && before.Packages == peer.Packages && before.Cached == peer.Cached && before.Status == peer.Status && before.Failure == peer.Failure {
			return nil
		}
		if err := store.SaveConfigurationSyncState(ctx, db, peer); err != nil {
			return err
		}
		if side == "source" {
			return nil
		}
		scoped := store.WithUser(ctx, peer.User)
		status, err := store.ReadConfigurationFollow(scoped, db)
		if err != nil {
			return err
		}
		_, err = store.RecordEvents(scoped, db, node.ID(), []protocol.Event{{Kind: "configuration_follow_changed", Data: status}})
		changed = err == nil
		return err
	})
	if changed && err == nil {
		node.publish()
	}
	return err
}

func (node *Node) pullConfiguration(ctx context.Context, address link.EndpointAddress, peer store.ConfigurationSyncPeer) {
	report := protocol.ConfigurationSyncRequest{Action: "report", Configuration: peer.Config, Plugins: peer.Packages, Cached: peer.Cached, State: "synced"}
	manifest, err := node.callSync(ctx, address, protocol.ConfigurationSyncRequest{Action: "manifest"})
	if err == nil && (peer.Config == "" || peer.Config != manifest.Configuration || peer.Packages != manifest.Plugins) {
		report.State = "syncing"
		if err := node.recordSyncState(ctx, address.ID, "source", report); err != nil {
			return
		}
		_, _ = node.callSync(ctx, address, report)
		var doc protocol.ConfigurationSyncReply
		doc, err = node.callSync(ctx, address, protocol.ConfigurationSyncRequest{Action: "document"})
		if err == nil {
			peer, err = node.installSyncDocument(ctx, peer, doc)
		}
	}
	switch {
	case ctx.Err() != nil:
		return
	case errors.Is(err, interruptedSync):
		if report.State != "syncing" {
			return
		}
		report.State = "pending"
	case err != nil:
		report.State, report.Failure = "failed", syncFailureMessage(err)
	default:
		report.State = "synced"
		report.Configuration, report.Plugins, report.Cached = peer.Config, peer.Packages, peer.Cached
	}
	if err != nil || peer.Status != "synced" {
		if err := node.recordSyncState(ctx, address.ID, "source", report); err != nil {
			return
		}
	}
	_, _ = node.callSync(ctx, address, report)
}

func syncFailureMessage(err error) string {
	var f *protocol.Fault
	if errors.As(err, &f) {
		if message := publicSyncFailure(f.Message); message != syncApplyFailure {
			return message
		}
		if reason := f.ConfigurationReason(); f.Code == protocol.ErrorCodeNotConfigured && reason.Known() {
			return fmt.Sprintf("%s (%s)", syncApplyFailure, reason)
		}
		return publicSyncFailure(fmt.Sprintf("%s (%s)", syncApplyFailure, f.Code))
	}
	return syncApplyFailure
}

// A failed report crosses the Link and is displayed in settings. Retain
// public diagnostics and known protocol codes, including on receipt.
func publicSyncFailure(message string) string {
	switch message {
	case syncExportFailure.Message, syncPackageUnavailable.Message, syncPackageInvalid.Message, "plugin package signature is invalid", "plugin is incompatible with this executor",
		"connection package is unavailable", "the package's settings destinations could not be resolved":
		return message
	}
	if rest, ok := strings.CutPrefix(message, syncApplyFailure+" ("); ok {
		value, closed := strings.CutSuffix(rest, ")")
		var code protocol.ErrorCode
		if closed && (protocol.ConfigurationReason(value).Known() || code.UnmarshalText([]byte(value)) == nil) {
			return message
		}
	}
	return syncApplyFailure
}

func (node *Node) installSyncDocument(ctx context.Context, peer store.ConfigurationSyncPeer, reply protocol.ConfigurationSyncReply) (store.ConfigurationSyncPeer, error) {
	doc, err := store.ParseConfiguration(reply.Document)
	if err != nil {
		return peer, err
	}
	config, packages, err := doc.SyncFingerprints()
	if err != nil || doc.Node != peer.Peer || config != reply.Configuration || packages != reply.Plugins {
		return peer, errors.New("configuration fingerprint mismatch")
	}
	scoped := store.WithUser(ctx, peer.User)
	targets, err := node.stageSyncPackages(scoped, peer, doc)
	if err != nil {
		return peer, err
	}
	node.locks.settings.Lock()
	defer node.locks.settings.Unlock()
	unlock := node.agent.LockPublication()
	var changes []protocol.Event
	err = node.profile.Store.Node.Write(scoped, func(db *sql.Conn) error {
		current, err := store.SyncPeer(ctx, db, node.ID(), peer.Peer, "source")
		if err != nil || current.User.ID != peer.User.ID {
			return permissionDenied()
		}
		result, err := node.applySyncDocument(scoped, db, doc, targets)
		if err != nil {
			return err
		}
		changes, err = node.followKnowledgeStorage(scoped, db, protocol.Request{}, result.Events)
		if err != nil {
			return err
		}
		if _, err = store.RecordEvents(scoped, db, node.ID(), changes); err != nil {
			return err
		}
		peer.Config, peer.Packages, peer.Cached, peer.Status, peer.Failure = config, packages, len(doc.Plugins), "synced", ""
		return store.SaveConfigurationSyncState(scoped, db, peer)
	})
	if err == nil {
		node.conversationEvents(changes)
	}
	unlock()
	if err == nil {
		node.configurationCommitted(scoped, changes, nil, true)
	}
	return peer, err
}
