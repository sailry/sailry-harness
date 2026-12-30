//go:build !sailry_no_remote

package link

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	lpprotocol "github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/p2p/protocol/ping"
	ma "github.com/multiformats/go-multiaddr"
	multistream "github.com/multiformats/go-multistream"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

const (
	libp2pNodeALPN        = wire.NodeALPN
	libp2pPairALPN        = wire.PairALPN
	libp2pMaxOpenStreams  = 2 * maxConnections * maxStreams
	libp2pMaxIncomingNode = maxConnections - maxPairings
	libp2pConnectTimeout  = 6 * time.Second
	libp2pRTTProbePeriod  = 3 * time.Second
	libp2pRTTProbeTimeout = 3 * time.Second
	libp2pCompactRTTMS    = 150
)

func libp2pProtocol(alpn string) lpprotocol.ID { return lpprotocol.ID("/" + alpn) }

// Incoming Node streams share the Link's compression state per peer, not per
// physical connection. Pairing uses separate, single-stream lifetimes.
type libp2pConnection struct {
	endpoint *libp2pEndpoint
	peer     peer.ID
	id       protocol.NodeID
	alpn     string
	incoming bool
	ctx      context.Context
	cancel   context.CancelCauseFunc
	accepts  chan peertransport.Stream

	// Protected by endpoint.mu.
	path       network.Conn // A Pair connection is pinned once its only stream opens.
	route      string
	rttMS      *uint64
	rttRoute   string
	rttAt      time.Time
	rttProbing bool
	changed    chan struct{}
	closed     *peertransport.CloseReason
	opened     bool
	streams    int
	lanWake    chan []string // nil requests fresh listeners on the current route

	// The LAN watcher owns both sides of a relay handoff: the desktop's
	// next reservation notification, or the controller's next pull.
	relayNotice chan struct{}
	relayPull   chan struct{}
}

var _ peertransport.Connection = (*libp2pConnection)(nil)

func (endpoint *libp2pEndpoint) Connect(ctx context.Context, address peertransport.Address, alpn string) (peertransport.Connection, error) {
	return endpoint.connect(ctx, address, alpn, nil)
}

func (endpoint *libp2pEndpoint) connect(ctx context.Context, address peertransport.Address, alpn string, selected []libp2pRelaySpec) (peertransport.Connection, error) {
	if alpn != libp2pNodeALPN && alpn != libp2pPairALPN {
		return nil, invalidLink("unsupported libp2p Link protocol")
	}
	info, err := libp2pAddressInfo(address)
	if err != nil {
		return nil, err
	}
	if info.ID == endpoint.host.ID() {
		return nil, invalidLink("invalid libp2p Link peer")
	}
	endpoint.mu.Lock()
	if endpoint.ctx.Err() != nil {
		endpoint.mu.Unlock()
		return nil, peertransport.ErrClosed
	}
	if endpoint.pendingDials >= 2*maxConnections {
		endpoint.mu.Unlock()
		return nil, libp2pCapacity()
	}
	endpoint.pendingDials++
	endpoint.peerWork.Add(1)
	endpoint.mu.Unlock()
	defer func() {
		endpoint.mu.Lock()
		endpoint.pendingDials--
		endpoint.mu.Unlock()
		endpoint.peerWork.Done()
	}()
	revokeDial := endpoint.gater.authorizeDial(info)
	defer revokeDial()
	// Sailry owns reconnect pacing in client.observe; clear Swarm's quadratic
	// dial backoff so transient failures never lock out retries for minutes.
	endpoint.clearDialBackoff(info.ID)
	timeout := libp2pConnectTimeout
	for _, addr := range info.Addrs {
		if relayID, ok := libp2pCircuitRelay(addr); ok {
			// A cold circuit authenticates both the relay and the destination.
			// Allow the full Link budget without extending direct-only dials.
			timeout = ioTimeout
			endpoint.clearDialBackoff(relayID)
		}
	}
	dial, cancel := context.WithTimeout(ctx, timeout)
	stop := context.AfterFunc(endpoint.ctx, cancel)
	defer func() { stop(); cancel() }()
	// Add candidate addresses and dial via Swarm directly instead of
	// BasicHost.Connect so Sailry does not stall up to 5s waiting on libp2p
	// IdentifyWait before running its own CallInspect handshake.
	endpoint.host.Peerstore().AddAddrs(info.ID, info.Addrs, peerstore.TempAddrTTL)
	dialCtx := network.WithAllowLimitedConn(dial, "Sailry Link relay fallback")
	connectedness := endpoint.host.Network().Connectedness(info.ID)
	if connectedness != network.Connected && connectedness != network.Limited {
		if err := endpoint.dialPeer(dialCtx, info); err != nil {
			return nil, fmt.Errorf("connect libp2p peer: %w", err)
		}
	}
	if err := dial.Err(); err != nil {
		return nil, err
	}
	endpoint.mu.Lock()
	defer endpoint.mu.Unlock()
	if endpoint.ctx.Err() != nil {
		return nil, peertransport.ErrClosed
	}
	var authenticated bool
	var pinned network.Conn
	for _, path := range endpoint.host.Network().ConnsToPeer(info.ID) {
		if path.IsClosed() {
			continue
		}
		id, ok := libp2pNodeID(path)
		if !ok || path.RemotePeer() != info.ID || id != address.ID {
			continue
		}
		authenticated = true
		if selected == nil {
			break
		}
		if matchesPairingNetwork(path.RemoteMultiaddr(), selected) {
			pinned = path
			break
		}
	}
	if !authenticated {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "libp2p peer identity could not be verified"}
	}
	if selected != nil && pinned == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "no live pairing path matches the selected network"}
	}
	conn := endpoint.addConnectionLocked(info.ID, address.ID, alpn, false, pinned)
	if conn == nil {
		return nil, libp2pCapacity()
	}
	return conn, nil
}

func libp2pCapacity() error {
	return &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "libp2p Link capacity exhausted"}
}

func (endpoint *libp2pEndpoint) addConnectionLocked(p peer.ID, id protocol.NodeID, alpn string, incoming bool, path network.Conn) *libp2pConnection {
	var backlog int
	switch {
	case incoming && alpn == libp2pNodeALPN:
		if len(endpoint.incomingNodes) >= libp2pMaxIncomingNode {
			return nil
		}
		backlog = maxStreams
	case incoming:
		if endpoint.incomingPairs >= maxPairings {
			return nil
		}
		endpoint.incomingPairs++
		backlog = 1
	case alpn == libp2pNodeALPN:
		if endpoint.outgoingNodes == 2*maxConnections {
			return nil
		}
		endpoint.outgoingNodes++
	default:
		if endpoint.outgoingPairs == maxPairings {
			return nil
		}
		endpoint.outgoingPairs++
	}
	ctx, cancel := context.WithCancelCause(endpoint.ctx)
	conn := &libp2pConnection{endpoint: endpoint, peer: p, id: id, alpn: alpn, incoming: incoming, path: path,
		ctx: ctx, cancel: cancel, changed: make(chan struct{}),
	}
	conn.route = conn.preferredRouteLocked()
	endpoint.connections[conn] = struct{}{}
	if incoming {
		conn.accepts = make(chan peertransport.Stream, backlog)
		if alpn == libp2pNodeALPN {
			endpoint.incomingNodes[p] = conn
		}
	}
	return conn
}

func (endpoint *libp2pEndpoint) receive(raw network.Stream) {
	id, ok := libp2pNodeID(raw.Conn())
	if !ok {
		_ = raw.ResetWithError(network.StreamProtocolViolation)
		return
	}
	if !endpoint.queueIncoming(raw, id) {
		_ = raw.ResetWithError(network.StreamResourceLimitExceeded)
	}
}

func (endpoint *libp2pEndpoint) queueIncoming(raw network.Stream, id protocol.NodeID) bool {
	endpoint.mu.Lock()
	defer endpoint.mu.Unlock()
	if endpoint.ctx.Err() != nil || raw.Conn().IsClosed() || endpoint.streams >= libp2pMaxOpenStreams {
		return false
	}
	p := raw.Conn().RemotePeer()
	var conn *libp2pConnection
	switch raw.Protocol() {
	case libp2pProtocol(libp2pNodeALPN):
		conn = endpoint.incomingNodes[p]
	case libp2pProtocol(libp2pPairALPN):
	default:
		return false
	}
	first := conn == nil
	if first {
		if raw.Protocol() == libp2pProtocol(libp2pNodeALPN) {
			conn = endpoint.addConnectionLocked(p, id, libp2pNodeALPN, true, nil)
		} else {
			conn = endpoint.addConnectionLocked(p, id, libp2pPairALPN, true, raw.Conn())
		}
	}
	if conn == nil || !conn.admitStreamLocked() {
		if first && conn != nil {
			conn.closeLocked("local", 0, "Link stream not admitted")
		}
		return false
	}
	conn.accepts <- conn.newStreamLocked(raw)
	if first {
		endpoint.accepts = append(endpoint.accepts, conn)
		close(endpoint.acceptReady)
		endpoint.acceptReady = make(chan struct{})
	}
	return true
}

func (endpoint *libp2pEndpoint) Accept(ctx context.Context) (peertransport.Connection, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		endpoint.mu.Lock()
		if endpoint.ctx.Err() != nil {
			endpoint.mu.Unlock()
			return nil, peertransport.ErrClosed
		}
		if len(endpoint.accepts) > 0 {
			conn := endpoint.accepts[0]
			endpoint.accepts = slices.Delete(endpoint.accepts, 0, 1)
			endpoint.mu.Unlock()
			return conn, nil
		}
		ready := endpoint.acceptReady
		endpoint.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-endpoint.ctx.Done():
		case <-ready:
		}
	}
}

func (conn *libp2pConnection) AcceptBi(ctx context.Context) (peertransport.Stream, error) {
	if !conn.incoming {
		return nil, invalidLink("outgoing libp2p Link connections do not accept streams")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-conn.ctx.Done():
		return nil, peertransport.ErrClosed
	case stream := <-conn.accepts:
		if conn.ctx.Err() != nil {
			_ = stream.Close()
			return nil, peertransport.ErrClosed
		}
		return stream, nil
	}
}

func (conn *libp2pConnection) OpenBi(ctx context.Context) (peertransport.Stream, error) {
	if conn.incoming {
		return nil, invalidLink("incoming libp2p Link connections do not open streams")
	}
	return conn.openBi(ctx)
}

func (conn *libp2pConnection) openBi(ctx context.Context) (peertransport.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	endpoint := conn.endpoint
	endpoint.mu.Lock()
	conn.refreshPathLocked()
	if conn.ctx.Err() != nil {
		endpoint.mu.Unlock()
		return nil, peertransport.ErrClosed
	}
	if conn.alpn == libp2pPairALPN && conn.opened {
		endpoint.mu.Unlock()
		return nil, invalidLink("libp2p pairing uses one stream")
	}
	if !conn.admitStreamLocked() {
		endpoint.mu.Unlock()
		return nil, libp2pCapacity()
	}
	conn.opened = true
	pinned := conn.path
	endpoint.mu.Unlock()

	opening, cancel := context.WithTimeout(ctx, ioTimeout)
	stop := context.AfterFunc(conn.ctx, cancel)
	defer func() { stop(); cancel() }()
	opts := network.WithAllowLimitedConn(network.WithNoDial(opening, "existing Sailry Link session"), "Sailry Link relay fallback")
	var raw network.Stream
	var err error
	if pinned != nil {
		raw, err = openPinnedProtocol(opts, pinned, libp2pProtocol(libp2pPairALPN))
	} else {
		// For unpinned sessions Swarm prefers direct paths, with circuit fallback.
		raw, err = endpoint.host.NewStream(opts, conn.peer, libp2pProtocol(conn.alpn))
	}
	if err != nil {
		conn.releaseStream()
		return nil, err
	}
	owned := false
	defer func() {
		if !owned {
			_ = raw.Reset()
			conn.releaseStream()
		}
	}()
	if id, ok := libp2pNodeID(raw.Conn()); !ok || id != conn.id || raw.Conn().RemotePeer() != conn.peer {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "libp2p stream peer identity could not be verified"}
	}
	endpoint.mu.Lock()
	defer endpoint.mu.Unlock()
	if err := opening.Err(); err != nil {
		return nil, err
	}
	if conn.ctx.Err() != nil || raw.Conn().IsClosed() {
		return nil, peertransport.ErrClosed
	}
	if conn.alpn == libp2pPairALPN {
		conn.path = raw.Conn()
		conn.refreshPathLocked()
	}
	owned = true
	return conn.newStreamLocked(raw), nil
}

// A stream stays on its physical path even when a better route wins for new
// streams. Sample that path and any fresh, matching RTT once, without probing.
func (conn *libp2pConnection) newStreamLocked(raw network.Stream) *libp2pStream {
	stream := newLibp2pStream(raw, conn.ctx, conn.releaseStream)
	route := libp2pRouteOf(raw.Conn())
	stream.compact = route == "relay" || route == "p2p" && conn.route == route && conn.rttRoute == route &&
		conn.rttMS != nil && *conn.rttMS >= libp2pCompactRTTMS && time.Since(conn.rttAt) <= 2*libp2pRTTProbePeriod
	return stream
}

// Host.NewStream reselects a connection by peer. Pairing and transport
// liveness checks must negotiate on the exact path being validated.
func openPinnedProtocol(ctx context.Context, path network.Conn, pid lpprotocol.ID) (network.Stream, error) {
	raw, err := path.NewStream(ctx)
	if err != nil {
		return nil, err
	}
	if err := raw.SetProtocol(pid); err != nil {
		_ = raw.ResetWithError(network.StreamResourceLimitExceeded)
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.ResetWithError(network.StreamProtocolNegotiationFailed) })
	err = multistream.SelectProtoOrFail(pid, raw)
	if !stop() {
		return nil, ctx.Err()
	}
	if err != nil {
		_ = raw.ResetWithError(network.StreamProtocolNegotiationFailed)
		return nil, err
	}
	return raw, nil
}

func (conn *libp2pConnection) admitStreamLocked() bool {
	endpoint := conn.endpoint
	if conn.ctx.Err() != nil || endpoint.streams >= libp2pMaxOpenStreams || conn.streams >= maxStreams {
		return false
	}
	conn.streams++
	endpoint.streams++
	endpoint.peerWork.Add(1)
	return true
}

func (conn *libp2pConnection) releaseStream() {
	endpoint := conn.endpoint
	endpoint.mu.Lock()
	conn.streams--
	endpoint.streams--
	endpoint.mu.Unlock()
	endpoint.peerWork.Done()
}

func libp2pRouteOf(path network.Conn) string {
	if path.IsClosed() {
		return ""
	}
	if _, err := path.RemoteMultiaddr().ValueForProtocol(ma.P_CIRCUIT); err == nil {
		return "relay"
	}
	return "p2p"
}

func (conn *libp2pConnection) preferredRouteLocked() string {
	if conn.path != nil {
		return libp2pRouteOf(conn.path)
	}
	var route string
	for _, path := range conn.endpoint.host.Network().ConnsToPeer(conn.peer) {
		switch libp2pRouteOf(path) {
		case "p2p":
			return "p2p"
		case "relay":
			route = "relay"
		}
	}
	return route
}

func (conn *libp2pConnection) refreshPathLocked() {
	if conn.closed != nil {
		return
	}
	route := conn.preferredRouteLocked()
	if route == "" {
		conn.closeLocked("transport", 0, "all libp2p paths closed")
		return
	}
	if conn.route != route {
		conn.route = route
		// Never carry a previous route's RTT (e.g. relay latency) onto the new path.
		conn.rttMS = nil
		conn.rttRoute = ""
		conn.rttAt = time.Time{}
		// Re-inspect the path that actually won (including DCUtR upgrades).
		conn.wakeLANLocked(nil)
		close(conn.changed)
		conn.changed = make(chan struct{})
	}
}

func (endpoint *libp2pEndpoint) pathChanged(p peer.ID, lost network.Conn) {
	var disconnected bool
	endpoint.mu.Lock()
	if lost != nil {
		for relay := range endpoint.reservations {
			if relay.leg == lost {
				disconnected = disconnected || slices.Contains(endpoint.activeRelays, relay)
				relay.leg = nil
				relay.refresh()
				endpoint.notifyReservationsLocked()
			}
		}
	}
	for conn := range endpoint.connections {
		if conn.peer == p {
			conn.refreshPathLocked()
		}
	}
	endpoint.mu.Unlock()
	if disconnected {
		var incident linkOutage
		opened := lost.Stat().Opened
		if opened.IsZero() || opened.After(time.Now()) {
			opened = time.Now()
		}
		incident.failed(endpoint.ctx, "relay_disconnect", "active", "closed", opened)
	}
}

func (conn *libp2pConnection) Info(ctx context.Context) (peertransport.ConnectionInfo, error) {
	if err := ctx.Err(); err != nil {
		return peertransport.ConnectionInfo{}, err
	}
	conn.endpoint.mu.Lock()
	conn.refreshPathLocked()
	info := peertransport.ConnectionInfo{RemoteID: conn.id, ALPN: conn.alpn, Route: conn.route}
	if conn.rttMS != nil && conn.rttRoute == conn.route {
		rtt := *conn.rttMS
		info.RTTMS = &rtt
	}
	if conn.closed != nil {
		reason := *conn.closed
		info.Closed = &reason
	}
	shouldProbe := conn.closed == nil && conn.ctx.Err() == nil && conn.alpn == libp2pNodeALPN && !conn.rttProbing &&
		(conn.route == "p2p" || conn.route == "relay") &&
		(conn.rttMS == nil || conn.rttRoute != conn.route || time.Since(conn.rttAt) >= libp2pRTTProbePeriod)
	probeRoute := conn.route
	if shouldProbe {
		conn.rttProbing = true
		conn.endpoint.peerWork.Go(func() { conn.probeRTT(probeRoute) })
	}
	conn.endpoint.mu.Unlock()
	return info, nil
}

// probeRTT measures end-to-end libp2p ping RTT over the active route without
// dialing new connections: direct P2P probes disallow limited relay streams so
// a P2P badge never displays relay latency.
func (conn *libp2pConnection) probeRTT(expectedRoute string) {
	defer func() {
		conn.endpoint.mu.Lock()
		conn.rttProbing = false
		conn.endpoint.mu.Unlock()
	}()
	started := time.Now()
	probeCtx, cancel := context.WithTimeout(conn.ctx, libp2pRTTProbeTimeout)
	defer cancel()
	defer func() {
		// A NAT mapping can disappear without a path notification. Use the
		// existing telemetry timeout as a trigger, not as proof of failure.
		// Only a published, outgoing session owns this recovery decision.
		if probeCtx.Err() != context.DeadlineExceeded {
			return
		}
		conn.endpoint.mu.Lock()
		active := !conn.incoming && conn.lanWake != nil && conn.closed == nil && conn.route == expectedRoute
		conn.endpoint.mu.Unlock()
		if active {
			if retire := conn.checkPaths(conn.ctx, nil, false, started); retire != nil {
				retire()
			}
		}
	}()
	probeCtx = network.WithNoDial(probeCtx, "rtt-probe")
	if expectedRoute == "relay" {
		probeCtx = network.WithAllowLimitedConn(probeCtx, "ping")
	}
	results := ping.Ping(probeCtx, conn.endpoint.host, conn.peer)
	select {
	case <-probeCtx.Done():
		return
	case res, ok := <-results:
		cancel()
		if !ok || res.Error != nil || res.RTT < 0 {
			return
		}
		ms := uint64((res.RTT + 500*time.Microsecond) / time.Millisecond)
		conn.endpoint.mu.Lock()
		if conn.closed == nil && conn.route == expectedRoute {
			conn.rttMS = &ms
			conn.rttRoute = expectedRoute
			conn.rttAt = time.Now()
		}
		conn.endpoint.mu.Unlock()
	}
}

func (conn *libp2pConnection) WaitPath(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	conn.endpoint.mu.Lock()
	previous := conn.route
	conn.refreshPathLocked()
	changed, closed, current := conn.changed, conn.closed != nil, conn.route
	conn.endpoint.mu.Unlock()
	if closed {
		return peertransport.ErrClosed
	}
	if previous != current {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-conn.ctx.Done():
		return peertransport.ErrClosed
	case <-changed:
		return nil
	}
}

func (conn *libp2pConnection) Close(code uint64, reason string) error {
	conn.endpoint.mu.Lock()
	conn.closeLocked("local", code, reason)
	conn.endpoint.mu.Unlock()
	return nil
}

// The logical connection owns streams across all physical paths. Cancel it
// only when the transport has no remaining route, not on one failed inspection.
func (conn *libp2pConnection) retainAfterProbe() bool {
	conn.endpoint.mu.Lock()
	defer conn.endpoint.mu.Unlock()
	conn.refreshPathLocked()
	return conn.closed == nil
}

func (conn *libp2pConnection) closeLocked(kind string, code uint64, reason string) {
	endpoint := conn.endpoint
	if conn.closed != nil {
		return
	}
	conn.closed = &peertransport.CloseReason{Kind: kind, Code: code, Reason: reason}
	conn.route = ""
	var cause error
	if kind == "local" && code == peerRevokedCloseCode && conn.incoming && conn.alpn == libp2pNodeALPN {
		cause = errLibp2pAccessRevoked
	}
	conn.cancel(cause)
	close(conn.changed)
	delete(endpoint.connections, conn)
	if conn.incoming {
		endpoint.accepts = slices.DeleteFunc(endpoint.accepts, func(queued *libp2pConnection) bool { return queued == conn })
		for range len(conn.accepts) {
			select {
			case <-conn.accepts:
			default:
			}
		}
		if conn.alpn == libp2pNodeALPN {
			delete(endpoint.incomingNodes, conn.peer)
		} else {
			endpoint.incomingPairs--
		}
	} else if conn.alpn == libp2pNodeALPN {
		endpoint.outgoingNodes--
	} else {
		endpoint.outgoingPairs--
	}
}
