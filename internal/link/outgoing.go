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
	link.mu.RUnlock()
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
	target := link.currentAddress(address)
	dialAddress, err := libp2pDialAddress(target)
	if err != nil {
		return nil, false, err
	}
	slot.mu.Lock()
	cached, cachedAddress, cachedInfo := slot.connection, slot.address, slot.info
	failed := slot.failedDial
	slot.mu.Unlock()
	if failed != nil && failed != previousFailure && addressIncludes(failed.address, target) && addressIncludes(target, failed.address) {
		fault := failed.fault
		return nil, false, &fault
	}
	if cached != nil && addressIncludes(cachedAddress, target) {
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
	info, listeners, err := link.inspectConnection(slotContext, connection)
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
		return nil, false, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "peer address changed"}
	}
	if info.Name != nil {
		if err := link.rememberPeerName(slotContext, address.ID, *info.Name); err != nil {
			return nil, false, err
		}
	}
	link.publishConnection(slot, target, connection, info, certified, listeners)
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
	info, listeners, err := link.inspectConnection(scoped, connection)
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
	link.publishConnection(slot, address, connection, info, certified, listeners)
	link.notifyPeers()
	accepted = true
	return nil
}

func (link *Link) publishConnection(slot *outgoingSlot, address EndpointAddress, connection peertransport.Connection, info PeerInfo, certified peertransport.ConnectionInfo, listeners []string) {
	ticks := link.ticks
	if ticks == nil {
		ticks = connectionTicks
	}
	telemetry := newConnectionTelemetry(slot.ctx, selectedConnectionInfo(certified), connection.Info, connection.WaitPath, ticks)
	slot.mu.Lock()
	slot.outage, slot.failedDial = linkOutage{}, nil
	previous, previousTelemetry := slot.connection, slot.telemetry
	slot.connection, slot.address, slot.info, slot.telemetry = connection, cloneAddress(address), info, telemetry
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

func (link *Link) inspectConnection(ctx context.Context, connection peertransport.Connection) (PeerInfo, []string, error) {
	started := time.Now()
	reply, err := link.inspection(ctx, connection.OpenBi)
	if err != nil {
		return PeerInfo{}, nil, err
	}
	if reply.Kind == wire.ReplyRejected {
		return PeerInfo{}, nil, reply.Rejected
	}
	if reply.Kind != wire.ReplyEndpoint || reply.Endpoint == nil {
		return PeerInfo{}, nil, invalidLink("endpoint inspection expected")
	}
	endpoint := reply.Endpoint
	if endpoint.HasNode != nil {
		certified, err := connection.Info(ctx)
		if err != nil {
			return PeerInfo{}, nil, linkNetwork(err)
		}
		if err := link.classifyPeer(ctx, certified.RemoteID, *endpoint.HasNode); err != nil {
			return PeerInfo{}, nil, err
		}
	} else if endpoint.Protocol != nil && *endpoint.Protocol >= 2 {
		return PeerInfo{}, nil, invalidLink("device type is required")
	}
	return PeerInfo{
		Execution: endpoint.Execution, Name: endpoint.Name, Platform: endpoint.Platform,
		SoftwareVersion: endpoint.SoftwareVersion, Protocol: endpoint.Protocol, Zstd: endpoint.Zstd,
		Latency: time.Since(started), HasNode: endpoint.HasNode,
	}, endpoint.LANListeners, nil
}
