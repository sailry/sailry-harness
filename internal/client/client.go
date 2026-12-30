// Package client owns ordered Node projections and controller request recovery.
package client

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"sync"
	"weak"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/memory"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

type Client struct {
	pluginStatusObservers   *pluginStatusObservers
	topicsMu                sync.Mutex
	topics                  map[*topicSubscription]struct{}
	forwardMu               sync.Mutex
	forwarders              map[*Forwarder]struct{}
	detailSlots             chan struct{}
	commandOutputs          map[commandOutputKey]*commandOutputWatch
	commandsMu              sync.Mutex
	commands                map[protocol.SessionID]*commandsWatch
	commandOwners           sync.WaitGroup
	workspaceMu             sync.Mutex
	workspaces              map[workspaceKey]*workspaceWatch
	workspaceOwners         sync.WaitGroup
	conversationDetails     map[string]conversationDetail
	conversationDetailReads map[string]*conversationDetailRead
	conversationDetailOrder []string
	conversationDetailBytes uint64
	transport               link.Transport
	mu                      sync.RWMutex
	project                 *Projection
	revision                uint64
	noResume                bool
	feed                    activityFeed
	connected               bool
	connection              link.ConnectionInfo
	connectionDone          chan struct{}
	err                     error
	callbacks               map[uint64]func()
	callback                uint64
	dispatched              func(kind string)
	retryMu                 sync.Mutex
	retry                   chan struct{}
	network                 networkRecovery

	lifecycle             sync.Mutex
	closing               context.Context
	abort                 context.CancelFunc
	context               context.Context
	stop                  context.CancelFunc
	watch                 *observation
	closed                bool
	conversationMu        sync.Mutex
	conversationInventory uint64 // guarded by conversationMu; unique across watches on this Client
	conversations         map[protocol.SessionID]*conversationWatch
	conversationBookmarks []conversationBookmark
	conversationOwners    sync.WaitGroup
	usageCache            *usageReadCache
	stopMemory            func()
}

func New(transport link.Transport) *Client {
	closing, abort := context.WithCancel(context.Background())
	c := &Client{
		pluginStatusObservers: newPluginStatusObservers(),
		detailSlots:           make(chan struct{}, 4),
		transport:             transport,
		project:               NewProjection(transport.Target(), 0),
		callbacks:             make(map[uint64]func()),
		closing:               closing,
		abort:                 abort,
		usageCache:            newUsageReadCache(),
	}
	weakClient := weak.Make(c)
	c.stopMemory = memory.Default().Register("client.caches", func(level memory.Level) {
		if level != memory.Pressure {
			return
		}
		if owner := weakClient.Value(); owner != nil {
			owner.trimCaches()
		}
	})
	runtime.AddCleanup(c, func(stop func()) { stop() }, c.stopMemory)
	return c
}

func (client *Client) trimCaches() {
	client.conversationMu.Lock()
	var watches []*conversationWatch
	if len(client.conversationDetails) > 0 {
		clear(client.conversationDetails)
		client.conversationDetailOrder = nil
		client.conversationDetailBytes = 0
		for _, w := range client.conversations {
			watches = append(watches, w)
		}
	}
	client.conversationMu.Unlock()
	client.usageCache.clear()
	for _, w := range watches {
		client.conversationChanged(w)
	}
}

func (client *Client) Target() protocol.NodeID { return client.transport.Target() }

// Prepare captures the identity that must be retained after an uncertain result.
func (client *Client) Prepare(command protocol.Command) protocol.Request {
	return protocol.NewRequest(client.Target(), copyValue(command))
}

func (client *Client) Dispatch(ctx context.Context, request protocol.Request) (link.Admission, error) {
	if request.Target != client.Target() {
		return link.Admission{}, fault(protocol.ErrorCodeWrongTarget, "request belongs to another Node")
	}
	client.mu.RLock()
	observe := client.dispatched
	client.mu.RUnlock()
	if observe != nil {
		kind := request.Command.Kind
		if kind == protocol.CallNativeModule {
			switch call := request.Command.Data.(type) {
			case *protocol.NativeModuleCall:
				if call != nil && call.Action != "" {
					kind = call.Action
				}
			case protocol.NativeModuleCall:
				if call.Action != "" {
					kind = call.Action
				}
			}
		}
		observe(kind)
	}
	return client.transport.Dispatch(ctx, request)
}

// Execute never resubmits a command when observation of its result is lost.
// Settle is Execute for a caller that wants such a result looked up.
func (client *Client) Execute(ctx context.Context, request protocol.Request) (protocol.Output, error) {
	admission, err := client.Dispatch(ctx, request)
	if err != nil {
		return protocol.Output{}, nodeCommandFailure(request, err)
	}
	select {
	case response, ok := <-admission.Completion:
		if !ok {
			return protocol.Output{}, nodeCommandFailure(request, unknownCompletion())
		}
		if response.Fault != nil {
			return protocol.Output{}, nodeCommandFailure(request, &link.FaultError{Fault: *response.Fault})
		}
		return response.Output, nil
	case <-ctx.Done():
		// Only a durable request has a stored outcome to query afterwards.
		if !request.Command.Durable() {
			return protocol.Output{}, fault(protocol.ErrorCodeCancelled, "request was cancelled before its completion")
		}
		return protocol.Output{}, nodeCommandFailure(request, unknownCompletion())
	}
}

func (client *Client) Do(ctx context.Context, command protocol.Command) (protocol.Output, error) {
	return client.Execute(ctx, client.Prepare(command))
}

// read runs a snapshot or history read. A read has no effect to recover, so a
// reply lost with its connection is Unavailable, which observation retries,
// rather than an unknown outcome, which would end it.
func (client *Client) read(ctx context.Context, command protocol.Command) (protocol.Output, error) {
	output, err := client.Do(ctx, command)
	if failure := observerFault(err); failure != nil && failure.Code == protocol.ErrorCodeOutcomeUnknown {
		cmd := DeliveredCommand(err)
		if cmd == "" {
			cmd = commandOrigin(protocol.Request{Command: command})
		}
		if ref, owned := DeliveredReport(err); ref != "" {
			// Keep the Node's diagnostic while preserving the read's retry policy.
			translated := *failure
			translated.Code = protocol.ErrorCodeUnavailable
			return output, &deliveredFault{error: &link.FaultError{Fault: translated}, ref: ref, owned: owned, command: cmd}
		}
		return output, &deliveredFault{error: fault(protocol.ErrorCodeUnavailable, "Link connection was lost before the reply"), command: cmd}
	}
	return output, err
}

// Outcome inspects a captured durable request without replaying its command.
func (client *Client) Outcome(ctx context.Context, request protocol.Request) (protocol.RequestOutcome, error) {
	if request.Target != client.Target() || request.Version != protocol.VERSION {
		return protocol.RequestOutcome{}, fault(protocol.ErrorCodeWrongTarget, "Node or protocol version mismatch")
	}
	if !request.Command.Durable() {
		return protocol.RequestOutcome{}, fault(protocol.ErrorCodeInvalidRequest, "only durable commands have a stored outcome")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return protocol.RequestOutcome{}, fault(protocol.ErrorCodeInvalidRequest, "request could not be encoded")
	}
	digest := blake3.Sum256(body)
	output, err := client.Do(ctx, protocol.Command{Kind: "inspect_request", Data: protocol.CommandInspectRequestPayload{ID: request.ID, Digest: hex.EncodeToString(digest[:])}})
	if err != nil {
		return protocol.RequestOutcome{}, err
	}
	result, err := payload[protocol.OutputRequestOutcomePayload](output.Data)
	if output.Kind != "request_outcome" || err != nil || result.ID != request.ID {
		return protocol.RequestOutcome{}, fault(protocol.ErrorCodeInternal, "request outcome response does not match the query")
	}
	return result.Outcome, nil
}

// Snapshot returns an independent read copy, including nested pointers and maps.
func (client *Client) Snapshot() protocol.Snapshot {
	client.mu.RLock()
	defer client.mu.RUnlock()
	if client.project.snapshot == nil {
		state := protocol.DefaultSnapshot()
		state.Node = client.Target()
		return state
	}
	return copyValue(*client.project.snapshot)
}

// ReadSnapshot returns a shared read-only view of the Node projection and its
// revision without copying nested slices or maps. Projection updates publish
// new slices via copy-on-write, so the returned value stays stable for readers.
// Callers must not modify any slice, map or pointer reachable from the result.
func (client *Client) ReadSnapshot() (protocol.Snapshot, uint64) {
	client.mu.RLock()
	defer client.mu.RUnlock()
	if client.project.snapshot == nil {
		state := protocol.DefaultSnapshot()
		state.Node = client.Target()
		return state, client.revision
	}
	return *client.project.snapshot, client.revision
}

// HostCapabilities copies only the fields used to project a host's project sources
// and installed tools, together with the revision they were read from.
func (client *Client) HostCapabilities() ([]string, []protocol.HostTool, uint64) {
	client.mu.RLock()
	defer client.mu.RUnlock()
	snapshot := client.project.snapshot
	if snapshot == nil {
		return nil, nil, client.revision
	}
	return slices.Clone(snapshot.ProjectSources), copyValue(snapshot.HostTools), client.revision
}

// Revision counts changes to the value Snapshot returns. It starts at zero and
// advances under the Snapshot lock whenever an update changes the Node
// projection, so equal revisions mean equal snapshots; connection, error and
// resource changes do not advance it. Read it before Snapshot: that snapshot is
// then at least as new, and a later change is announced through OnChange.
func (client *Client) Revision() uint64 {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.revision
}

// CredentialMetadataRevision advances on accepted snapshots and
// credential_changed events so controllers can invalidate list_credentials.
func (client *Client) CredentialMetadataRevision() uint64 {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.project.credential
}

// ProviderRevision changes with the provider projection, including model
// metadata backfilled in an authoritative snapshot at the same saved revision.
func (client *Client) ProviderRevision() uint64 {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.project.providers
}

// sessionKnown reads the Node projection in place; conversationMu may be held.
func (client *Client) sessionKnown(id protocol.SessionID) bool {
	client.mu.RLock()
	defer client.mu.RUnlock()
	_, ok := client.project.sessionIDs[id]
	return ok
}

// SessionExists looks up a session in the authenticated inventory. A caller
// can act on absence only after the live subscription has an authoritative view.
func (client *Client) SessionExists(id protocol.SessionID) (exists, known bool) {
	client.mu.RLock()
	defer client.mu.RUnlock()
	if !client.connected || client.project.snapshot == nil || client.project.recovery {
		return false, false
	}
	_, exists = client.project.sessionIDs[id]
	return exists, true
}

// RemovedSessions returns the sessions this Node's sessions_removed events
// named from position since on, and the position to read from next. Only
// the event confirms a removal; a session an authoritative snapshot stops
// listing, as after a permission is withdrawn, is not one. Removals made
// while the subscription recovered from a gap are not reported, nor those
// older than the latest 1024 when since lies further back.
func (client *Client) RemovedSessions(since uint64) ([]protocol.SessionID, uint64) {
	client.mu.RLock()
	defer client.mu.RUnlock()
	removed, next := client.project.removed, client.project.removals
	first := next - uint64(len(removed))
	since = min(max(since, first), next)
	return slices.Clone(removed[since-first:]), next
}

func (client *Client) Connected() bool {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.connected
}

func (client *Client) Connection() link.ConnectionInfo {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return copyValue(client.connection)
}

func (client *Client) Err() error {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.err
}

// WatchTaskAdmission keeps the matching turn admission receipt for the caller,
// even if the task finishes or the projection is replaced before it is read.
// Register before dispatching the request and release when its owner settles or closes.
func (client *Client) WatchTaskAdmission(request protocol.RequestID) (<-chan protocol.TurnSummary, func()) {
	result := make(chan protocol.TurnSummary, 1)
	client.mu.Lock()
	if client.project.admissions == nil {
		client.project.admissions = make(map[chan protocol.TurnSummary]protocol.RequestID)
	}
	client.project.admissions[result] = request
	client.mu.Unlock()
	return result, func() {
		client.mu.Lock()
		delete(client.project.admissions, result)
		client.mu.Unlock()
	}
}

// OnChange callbacks schedule presentation updates; they run outside Client locks.
func (client *Client) OnChange(callback func()) func() {
	client.mu.Lock()
	client.callback++
	id := client.callback
	client.callbacks[id] = callback
	client.mu.Unlock()
	return func() {
		client.mu.Lock()
		delete(client.callbacks, id)
		client.mu.Unlock()
	}
}

func (client *Client) changed() {
	client.mu.RLock()
	callbacks := make([]func(), 0, len(client.callbacks))
	for _, callback := range client.callbacks {
		callbacks = append(callbacks, callback)
	}
	client.mu.RUnlock()
	for _, callback := range callbacks {
		callback()
	}
}

func fault(code protocol.ErrorCode, message string) error {
	return &link.FaultError{Fault: protocol.Fault{Code: code, Message: message}}
}

func unknownCompletion() error {
	return fault(protocol.ErrorCodeOutcomeUnknown, "completion unavailable; query using the same request identifier")
}

func faultCode(err error) protocol.ErrorCode {
	var failed *link.FaultError
	if errors.As(err, &failed) {
		return failed.Fault.Code
	}
	var direct protocol.Fault
	if errors.As(err, &direct) {
		return direct.Code
	}
	var pointer *protocol.Fault
	if errors.As(err, &pointer) {
		return pointer.Code
	}
	return protocol.ErrorCodeInternal
}

func payload[T any](data any) (T, error) {
	switch data := data.(type) {
	case T:
		return data, nil
	case *T:
		if data != nil {
			return *data, nil
		}
	}
	var zero T
	return zero, fault(protocol.ErrorCodeInvalidRequest, "update payload does not match its kind")
}
