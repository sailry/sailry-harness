package link

import (
	"context"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

func (link *Link) slot(ctx context.Context, peer protocol.NodeID) (*outgoingSlot, error) {
	link.mu.Lock()
	if slot := link.outgoing[peer]; slot != nil {
		slot.users++
		link.mu.Unlock()
		return slot, nil
	}
	var candidates []*outgoingSlot
	if len(link.outgoing) >= maxConnections {
		for _, slot := range link.outgoing {
			if slot.users == 0 {
				slot.users++
				candidates = append(candidates, slot)
			}
		}
	}
	link.mu.Unlock()
	for _, slot := range candidates {
		slot.mu.Lock()
		connection := slot.connection
		slot.mu.Unlock()
		closed := connection == nil
		if connection != nil {
			scoped, cancel := link.operation(ctx, true)
			info, err := connection.Info(scoped)
			cancel()
			closed = err == nil && info.Closed != nil
		}
		evicted := false
		link.mu.Lock()
		slot.users--
		if closed && slot.users == 0 {
			for id, current := range link.outgoing {
				if current == slot {
					delete(link.outgoing, id)
					evicted = true
					break
				}
			}
		}
		link.mu.Unlock()
		if evicted {
			slot.cancel()
			slot.mu.Lock()
			connection, telemetry := slot.connection, slot.telemetry
			slot.connection, slot.telemetry = nil, nil
			slot.mu.Unlock()
			if telemetry != nil {
				telemetry.close()
				<-telemetry.done
			}
			if connection != nil {
				_ = connection.Close(0, "peer connection evicted")
			}
		}
	}
	link.mu.Lock()
	defer link.mu.Unlock()
	if slot := link.outgoing[peer]; slot != nil {
		slot.users++
		return slot, nil
	}
	if len(link.outgoing) >= maxConnections {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "Link connection capacity exhausted"}
	}
	lifetime, cancel := context.WithCancel(link.ctx)
	slot := &outgoingSlot{dial: make(chan struct{}, 1), ctx: lifetime, cancel: cancel, users: 1}
	slot.dial <- struct{}{}
	link.outgoing[peer] = slot
	return slot, nil
}

func (link *Link) releaseSlot(slot *outgoingSlot) {
	link.mu.Lock()
	slot.users--
	link.mu.Unlock()
}

func (link *Link) registered(peer protocol.NodeID, slot *outgoingSlot) error {
	if link.ctx.Err() != nil {
		return linkNetwork(link.ctx.Err())
	}
	if slot.ctx.Err() != nil {
		return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "peer connection changed"}
	}
	link.mu.RLock()
	defer link.mu.RUnlock()
	if !link.trusted[peer] {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer is not paired"}
	}
	if link.outgoing[peer] != slot {
		return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "peer connection changed"}
	}
	return nil
}

func (link *Link) currentAddress(address EndpointAddress) EndpointAddress {
	link.mu.RLock()
	remembered := link.addresses[address.ID]
	controller := link.handler == nil && link.selection != nil
	link.mu.RUnlock()
	if controller {
		address = currentDialHints(address, remembered)
	}
	return mergeAddress(address, remembered)
}

type dialFailure struct {
	address EndpointAddress
	fault   protocol.Fault
}

// Only share a plain availability failure. Cancellation, authorization and
// delivery-specific diagnostics belong to the caller that received them.
func (slot *outgoingSlot) recordDialFailure(ctx context.Context, target EndpointAddress, err error) {
	fault, ok := err.(*protocol.Fault)
	if ctx.Err() != nil || !ok || fault.Code != protocol.ErrorCodeUnavailable || fault.Details != nil || fault.ReportRef != "" {
		return
	}
	slot.mu.Lock()
	slot.failedDial = &dialFailure{address: target, fault: *fault}
	slot.mu.Unlock()
}

func (link *Link) connection(ctx context.Context, address EndpointAddress, execution bool) (peertransport.Connection, bool, error) {
	if !link.isTrusted(address.ID) || execution && !link.Direction(address.ID).AllowsOutbound() {
		return nil, false, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer is not paired"}
	}
	slot, err := link.slot(ctx, address.ID)
	if err != nil {
		return nil, false, err
	}
	defer link.releaseSlot(slot)
	// Inspect and WatchConnection can queue behind the same failing dial.
	// Only callers already waiting for that attempt may reuse its failure.
	slot.mu.Lock()
	previousFailure := slot.failedDial
	slot.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, false, linkNetwork(ctx.Err())
	case <-slot.ctx.Done():
		return nil, false, &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "peer connection changed"}
	case <-slot.dial:
	}
	defer func() { slot.dial <- struct{}{} }()
	slotContext, release := link.operation(ctx, false)
	stopSlot := context.AfterFunc(slot.ctx, release)
	defer func() { stopSlot(); release() }()
	if err := link.waitFirstPairing(slotContext, address.ID); err != nil {
		return nil, false, err
	}
	if err := link.registered(address.ID, slot); err != nil {
		return nil, false, err
	}
	if execution && !link.Direction(address.ID).AllowsOutbound() {
		return nil, false, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer is not an execution host"}
	}
	// A live session belongs to the certified peer, not to a particular set
	// of dial hints. Remotes created before a move still hold the old hints.
	slot.mu.Lock()
	cached, cachedInfo, failed := slot.connection, slot.info, slot.failedDial
	slot.mu.Unlock()
	if cached != nil {
		scoped, cancel := link.operation(slotContext, true)
		info, err := cached.Info(scoped)
		cancel()
		if err == nil && info.Closed == nil {
			if execution {
				if err := link.compatible(cachedInfo); err != nil {
					return nil, false, err
				}
			}
			return cached, cachedInfo.Zstd, nil
		}
	}
	target := link.currentAddress(address)
	if failed != nil && failed != previousFailure && addressIncludes(failed.address, target) && addressIncludes(target, failed.address) {
		fault := failed.fault
		return nil, false, &fault
	}
	dialAddress, err := link.pairedDialAddress(target)
	if err != nil {
		return nil, false, err
	}
	started := time.Now()
	scoped, cancel := link.operation(slotContext, true)
	connection, err := link.endpoint.Connect(scoped, dialAddress, wire.NodeALPN)
	cancel()
	if err != nil {
		slot.outage.failed(slotContext, "peer_reconnect", "dial", linkFailureReason(err), started)
		failure := linkNetwork(err)
		slot.recordDialFailure(slotContext, target, failure)
		return nil, false, failure
	}
	accepted := false
	defer func() {
		if !accepted {
			_ = connection.Close(0, "peer connection rejected")
		}
	}()
	scoped, cancel = link.operation(slotContext, true)
	certified, err := connection.Info(scoped)
	cancel()
	if err != nil || certified.RemoteID != address.ID || certified.ALPN != wire.NodeALPN {
		slot.outage.failed(slotContext, "peer_reconnect", "identity", "unverified", started)
		return nil, false, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer identity could not be verified"}
	}
	info, routes, err := link.inspectHandshake(slotContext, address.ID, connection.OpenBi, certified.Route == "relay")
	if err != nil {
		slot.outage.failed(slotContext, "peer_reconnect", "inspect", linkFailureReason(err), started)
		slot.recordDialFailure(slotContext, target, err)
		return nil, false, err
	}
	if execution {
		if err := link.compatible(info); err != nil {
			return nil, false, err
		}
	}
	link.trustUpdate.Lock()
	defer link.trustUpdate.Unlock()
	if err := link.registered(address.ID, slot); err != nil {
		return nil, false, err
	}
	if execution && !link.Direction(address.ID).AllowsOutbound() {
		return nil, false, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer is not an execution host"}
	}
	current := link.currentAddress(address)
	if !addressIncludes(target, current) || !addressIncludes(current, target) {
		// An incoming inspection may have learned this same listener while
		// the ordinary dial was still in flight.
		if len(routes.direct.Addrs) == 0 || !addressIncludes(current, routes.direct) {
			return nil, false, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "peer address changed"}
		}
	}
	if info.Name != nil {
		if err := link.rememberPeerName(slotContext, address.ID, *info.Name); err != nil {
			return nil, false, err
		}
	}
	if len(routes.direct.Addrs) != 0 {
		link.learnListenersLocked(slotContext, routes.direct)
	}
	link.learnRelayHintsLocked(slotContext, address.ID, routes.Reply)
	if err := link.registered(address.ID, slot); err != nil {
		return nil, false, err
	}
	link.publishConnection(slot, connection, info, certified, routes.Endpoint.LANListeners)
	accepted = true
	return connection, info.Zstd, nil
}

func (link *Link) UpdatePeer(ctx context.Context, address EndpointAddress) error {
	if !link.isTrusted(address.ID) {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer is not paired"}
	}
	dialAddress, err := libp2pDialAddress(address)
	if err != nil {
		return err
	}
	slot, err := link.slot(ctx, address.ID)
	if err != nil {
		return err
	}
	defer link.releaseSlot(slot)
	select {
	case <-ctx.Done():
		return linkNetwork(ctx.Err())
	case <-slot.ctx.Done():
		return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "peer connection changed"}
	case <-slot.dial:
	}
	defer func() { slot.dial <- struct{}{} }()
	if err := link.registered(address.ID, slot); err != nil {
		return err
	}
	link.mu.RLock()
	previous, existed := link.addresses[address.ID]
	previous = cloneAddress(previous)
	link.mu.RUnlock()
	scoped, cancel := link.operation(ctx, false)
	stopSlot := context.AfterFunc(slot.ctx, cancel)
	defer func() { stopSlot(); cancel() }()
	dialing, expire := link.timeoutContext(scoped, ioTimeout)
	connection, err := link.endpoint.Connect(dialing, dialAddress, wire.NodeALPN)
	expire()
	if err != nil {
		return linkNetwork(err)
	}
	accepted := false
	defer func() {
		if !accepted {
			_ = connection.Close(0, "peer connection rejected")
		}
	}()
	checking, release := link.timeoutContext(scoped, ioTimeout)
	certified, err := connection.Info(checking)
	release()
	if err != nil || certified.RemoteID != address.ID || certified.ALPN != wire.NodeALPN {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "peer identity could not be verified"}
	}
	info, routes, err := link.inspectPeer(scoped, address.ID, connection.OpenBi)
	if err != nil {
		return err
	}
	if err := link.compatible(info); err != nil {
		return err
	}
	link.trustUpdate.Lock()
	defer link.trustUpdate.Unlock()
	if err := link.registered(address.ID, slot); err != nil {
		return err
	}
	link.mu.RLock()
	current, present := link.addresses[address.ID]
	unchanged := existed == present && addressIncludes(previous, current) && addressIncludes(current, previous)
	link.mu.RUnlock()
	if !unchanged {
		return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "peer address changed"}
	}
	if err := link.store.Remember(scoped, address); err != nil {
		if faultValue(err).Code == protocol.ErrorCodeOutcomeUnknown {
			return errors.Join(err, link.reconcilePeer(scoped, address.ID))
		}
		return err
	}
	link.mu.Lock()
	link.addresses[address.ID] = cloneAddress(address)
	link.mu.Unlock()
	if info.Name != nil {
		if err := link.rememberPeerName(scoped, address.ID, *info.Name); err != nil {
			return err
		}
	}
	link.publishConnection(slot, connection, info, certified, routes.Endpoint.LANListeners)
	link.notifyPeers()
	accepted = true
	return nil
}

func (link *Link) publishConnection(slot *outgoingSlot, connection peertransport.Connection, info PeerInfo, certified peertransport.ConnectionInfo, listeners []string) {
	ticks := link.ticks
	if ticks == nil {
		ticks = connectionTicks
	}
	telemetry := newConnectionTelemetry(slot.ctx, selectedConnectionInfo(certified), connection.Info, connection.WaitPath, ticks)
	slot.mu.Lock()
	slot.outage, slot.failedDial = linkOutage{}, nil
	previous, previousTelemetry := slot.connection, slot.telemetry
	slot.connection, slot.info, slot.telemetry = connection, info, telemetry
	slot.mu.Unlock()
	link.notifyConnChanged()
	if previousTelemetry != nil {
		previousTelemetry.close()
		<-previousTelemetry.done
	}
	if previous != nil && previous != connection {
		_ = previous.Close(0, "peer address changed")
	}
	link.watchConnectionLAN(slot.ctx, connection, listeners)
}

func (link *Link) compatible(info PeerInfo) error {
	local := uint16(protocol.VERSION)
	return checkCompatibility(&local, &link.softwareVersion, info.Protocol, info.SoftwareVersion)
}

// The caller has already verified the Node identity and ALPN on this connection.
func (link *Link) inspectPeer(ctx context.Context, peer protocol.NodeID, open func(context.Context) (contextStream, error)) (PeerInfo, inspectionResult, error) {
	return link.inspectHandshake(ctx, peer, open, false)
}

func (link *Link) inspectHandshake(ctx context.Context, peer protocol.NodeID, open func(context.Context) (contextStream, error), freshRelay bool) (PeerInfo, inspectionResult, error) {
	if freshRelay {
		var cancel context.CancelFunc
		ctx, cancel = link.timeoutContext(ctx, ioTimeout)
		defer cancel()
	}
	started := time.Now()
	reply, err := link.inspection(ctx, open)
	// A fresh circuit can lose its first Inspect stream. Only repeat this
	// read-only handshake, on the same authenticated session and deadline.
	// A peer rejection is a reply, not a transport error. Never replay a call.
	if fault, ok := err.(*protocol.Fault); freshRelay && ok && fault.Code == protocol.ErrorCodeUnavailable &&
		fault.Details == nil && fault.ReportRef == "" && ctx.Err() == nil && link.isTrusted(peer) {
		reply, err = link.inspection(ctx, open)
	}
	if err != nil {
		return PeerInfo{}, inspectionResult{}, err
	}
	if reply.Kind == wire.ReplyRejected && reply.Rejected != nil {
		return PeerInfo{}, inspectionResult{}, reply.Rejected
	}
	if reply.Kind != wire.ReplyEndpoint || reply.Endpoint == nil {
		return PeerInfo{}, inspectionResult{}, invalidLink("endpoint inspection expected")
	}
	endpoint := reply.Endpoint
	if endpoint.HasNode != nil {
		if err := link.classifyPeer(ctx, peer, *endpoint.HasNode); err != nil {
			return PeerInfo{}, inspectionResult{}, err
		}
	} else if endpoint.Protocol != nil && *endpoint.Protocol >= 2 {
		return PeerInfo{}, inspectionResult{}, invalidLink("device type is required")
	}
	info := PeerInfo{
		Execution: endpoint.Execution, Name: endpoint.Name, Platform: endpoint.Platform,
		SoftwareVersion: endpoint.SoftwareVersion, Protocol: endpoint.Protocol, Zstd: endpoint.Zstd,
		Latency: time.Since(started), HasNode: endpoint.HasNode,
	}
	if reply.direct.ID != peer || link.compatible(info) != nil {
		reply.direct = EndpointAddress{}
	}
	return info, reply, nil
}
