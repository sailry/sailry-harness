//go:build !sailry_no_remote

package link

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/ping"
	ma "github.com/multiformats/go-multiaddr"
)

const pathProbeTimeout = 2 * time.Second

// An Inspect timeout alone is not evidence against a shared connection. Ask
// the muxer on that exact path to negotiate a protocol, independently of the
// Node handler. Even a refusal proves the path can still carry a round trip.
func silentPath(ctx context.Context, path network.Conn) bool {
	ctx = network.WithAllowLimitedConn(ctx, "verify existing Sailry path")
	s, err := openPinnedProtocol(ctx, path, ping.ID)
	if err == nil {
		_ = s.Reset()
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) && errors.Is(ctx.Err(), context.DeadlineExceeded) && !path.IsClosed()
}

// Include only pre-existing, matching first hops. A dial hint can contain
// approved DNS whereas a live leg always reports the resolved address.
func (ep *libp2pEndpoint) appendRelayLegs(paths []network.Conn, addr ma.Multiaddr, started time.Time) []network.Conn {
	id, circuit := libp2pCircuitRelay(addr)
	if !circuit {
		return paths
	}
	spec := libp2pRelaySpec{info: peer.AddrInfo{ID: id, Addrs: []ma.Multiaddr{addr[:len(addr)-2]}}}
	for _, leg := range ep.host.Network().ConnsToPeer(id) {
		if leg.IsClosed() || leg.Stat().Opened.After(started) || slices.Contains(paths, leg) {
			continue
		}
		if spec.matchesLeg(leg.RemotePeer(), leg.RemoteMultiaddr()) {
			paths = append(paths, leg)
		}
	}
	return paths
}

// A circuit can expire before roaming, leaving a cached first hop but no
// destination path for checkPaths to inspect. Swarm will reuse that leg on
// every dial. Race the check with the normal dial so a working LAN or another
// relay never waits for a bad leg. Only the transport dial may be retried;
// no Sailry stream has opened yet.
func (ep *libp2pEndpoint) dialPeer(ctx context.Context, info peer.AddrInfo) error {
	started := time.Now()
	var legs []network.Conn
	for _, addr := range info.Addrs {
		legs = ep.appendRelayLegs(legs, addr, started)
	}
	net := ep.host.Network()
	if len(legs) == 0 {
		_, err := net.DialPeer(ctx, info.ID)
		return err
	}
	checking, stop := context.WithCancel(ctx)
	defer stop()
	var checks sync.WaitGroup
	var retired atomic.Bool
	for _, leg := range legs {
		checks.Go(func() {
			// No earlier inspection failed here. Require two separate timeouts.
			for range 2 {
				probe, cancel := context.WithTimeout(checking, pathProbeTimeout)
				silent := silentPath(probe, leg)
				cancel()
				if !silent || checking.Err() != nil || ep.ctx.Err() != nil {
					return
				}
			}
			_ = leg.Close()
			retired.Store(true)
			var outage linkOutage
			outage.failed(ctx, "peer_path", "relay_leg", "timeout", started)
		})
	}
	_, err := net.DialPeer(ctx, info.ID)
	if err == nil {
		stop()
	}
	checks.Wait()
	if err != nil && retired.Load() && ctx.Err() == nil {
		ep.clearDialBackoff(info.ID)
		_, err = net.DialPeer(ctx, info.ID)
	}
	return err
}

// A circuit and the TCP/QUIC leg to its relay are separate connections. A
// lost first hop would otherwise be reused by every new circuit dial. Check
// it independently: never close a healthy shared relay just because one of
// the machines behind it is unreachable.
func (conn *libp2pConnection) checkPaths(ctx context.Context, probe contextStream, answered bool, started time.Time) func() {
	net := conn.endpoint.host.Network()
	var inspected network.Conn
	if s, ok := probe.(*libp2pStream); ok {
		inspected = s.raw.Conn()
	}
	var paths []network.Conn
	for _, p := range net.ConnsToPeer(conn.peer) {
		// A healthy new direct connection says nothing about an old subscription
		// still on a circuit. Conversely, never evict a concurrent replacement.
		if p.IsClosed() || p.RemotePeer() != conn.peer || p == inspected && answered {
			continue
		}
		if p != inspected {
			if at := p.Stat().Opened; at.IsZero() || at.After(started) {
				continue
			}
		}
		paths = conn.endpoint.appendRelayLegs(paths, p.RemoteMultiaddr(), started)
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, pathProbeTimeout)
	defer cancel()
	stop := context.AfterFunc(conn.ctx, cancel)
	defer stop()
	var checks sync.WaitGroup
	for i, p := range paths {
		checks.Go(func() {
			if !silentPath(bounded, p) {
				paths[i] = nil
			}
		})
	}
	checks.Wait()
	failed := slices.DeleteFunc(paths, func(p network.Conn) bool { return p == nil })
	if len(failed) == 0 || ctx.Err() != nil || conn.ctx.Err() != nil {
		return nil
	}
	return func() {
		if ctx.Err() != nil || conn.ctx.Err() != nil {
			return
		}
		var outage linkOutage
		for _, p := range failed {
			if !p.IsClosed() {
				stage := libp2pRouteOf(p)
				if p.RemotePeer() != conn.peer {
					stage = "relay_leg"
				}
				_ = p.Close()
				outage.failed(ctx, "peer_path", stage, "timeout", started)
			}
		}
	}
}
