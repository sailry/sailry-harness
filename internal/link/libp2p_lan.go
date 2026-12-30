//go:build !sailry_no_remote

package link

import (
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"time"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

const (
	libp2pLANLimit       = wire.MaxLANListeners
	libp2pLANDialTimeout = 3 * time.Second
)

func (ep *libp2pEndpoint) lanPrefixes() []netip.Prefix {
	addrs, err := ep.lanInterfaces()
	if err != nil {
		return nil
	}
	var prefixes []netip.Prefix
	for _, addr := range addrs {
		p, err := netip.ParsePrefix(addr.String())
		if err != nil || !p.Addr().IsPrivate() || !p.Masked().Addr().IsPrivate() {
			continue
		}
		prefixes = append(prefixes, p)
	}
	return prefixes
}

func lanListenerIP(addr ma.Multiaddr) netip.Addr {
	if !libp2pDirectAddr(addr, false) {
		return netip.Addr{}
	}
	ip, err := netip.ParseAddr(addr[0].Value())
	if err != nil || !ip.IsPrivate() || ip.Is4In6() {
		return netip.Addr{}
	}
	return ip
}

func (ep *libp2pEndpoint) lanListeners() []string {
	return ep.listenersOn(ep.lanPrefixes())
}

func (ep *libp2pEndpoint) listenersOn(prefixes []netip.Prefix) []string {
	var local []ma.Multiaddr
	for _, p := range prefixes {
		addr, err := manet.FromIP(p.Addr().AsSlice())
		if err == nil {
			local = append(local, addr)
		}
	}
	if len(local) == 0 {
		return nil
	}
	listeners, _ := manet.ResolveUnspecifiedAddresses(ep.host.Network().ListenAddresses(), local)
	var out []string
	for _, addr := range listeners {
		ip := lanListenerIP(addr)
		if !ip.IsValid() || !slices.ContainsFunc(prefixes, func(p netip.Prefix) bool { return p.Addr() == ip }) {
			continue
		}
		value := addr.String()
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
		if len(out) == libp2pLANLimit {
			break
		}
	}
	return out
}

func lanCandidates(listeners []string, prefixes []netip.Prefix) []ma.Multiaddr {
	if len(listeners) > libp2pLANLimit {
		return nil
	}
	var candidates []ma.Multiaddr
	for _, value := range listeners {
		if len(value) > libp2pMaxHintBytes {
			continue
		}
		addr, err := ma.NewMultiaddr(value)
		if err != nil || addr.String() != value {
			continue
		}
		ip := lanListenerIP(addr)
		if !ip.IsValid() || !slices.ContainsFunc(prefixes, func(p netip.Prefix) bool {
			if !p.Contains(ip) {
				return false
			}
			// Neither the network address nor directed broadcast is a peer.
			return !ip.Is4() || p.Bits() >= 31 || ip != p.Masked().Addr() && p.Contains(ip.Next())
		}) {
			continue
		}
		if !slices.ContainsFunc(candidates, addr.Equal) {
			candidates = append(candidates, addr)
		}
	}
	return candidates
}

func relayInspectStream(stream contextStream) bool {
	s, ok := stream.(*libp2pStream)
	return ok && s.raw.Protocol() == libp2pProtocol(libp2pNodeALPN) && libp2pRouteOf(s.raw.Conn()) == "relay"
}

func (conn *libp2pConnection) wakeLANLocked(listeners []string) {
	select {
	case conn.lanWake <- listeners:
	default:
	}
}

func (ep *libp2pEndpoint) wakeLANLocked(incomingOnly bool) {
	for conn := range ep.connections {
		if conn.route == "relay" && (!incomingOnly || conn.incoming) {
			conn.wakeLANLocked(nil)
		}
	}
}

func (ep *libp2pEndpoint) watchLANChanges() error {
	sub, err := ep.host.EventBus().Subscribe(new(event.EvtLocalAddressesUpdated))
	if err != nil {
		return err
	}
	ep.peerWork.Go(func() {
		defer sub.Close()
		for {
			select {
			case <-ep.ctx.Done():
				return
			case _, open := <-sub.Out():
				if !open {
					return
				}
				ep.mu.Lock()
				ep.wakeLANLocked(false)
				ep.mu.Unlock()
			}
		}
	})
	return nil
}

// Only paired Node sessions participate. The incoming side can also inspect
// back over the existing circuit when its own interfaces change; this needs
// neither an outbound address book entry nor an execution permission.
func (link *Link) watchLAN(parent context.Context, conn *libp2pConnection, initial []string) {
	ep := conn.endpoint
	ep.mu.Lock()
	defer ep.mu.Unlock()
	if conn.ctx.Err() != nil || parent.Err() != nil || conn.lanWake != nil {
		return
	}
	wake := make(chan []string, 1)
	conn.lanWake = wake
	// A confirmed reservation can change while a controller is still using
	// a healthy direct session. Signal over that session, without redialing.
	var reservations <-chan struct{}
	var advertised []string
	if conn.incoming && link.handler != nil {
		reservations = ep.reservationsReady
		conn.relayNotice = make(chan struct{})
		advertised = ep.relayHintsLocked()
	}
	// A reverse inspection learns the caller's actual listening ports even
	// when this device has no outgoing slot. It grants no execution access.
	if conn.incoming && conn.route == "p2p" {
		// If we are already inspecting outwards that handshake will learn it.
		outgoing := false
		for other := range ep.connections {
			if !other.incoming && other.peer == conn.peer && other.alpn == libp2pNodeALPN {
				outgoing = true
				break
			}
		}
		if !outgoing && slices.ContainsFunc(ep.host.Network().ConnsToPeer(conn.peer), func(path network.Conn) bool {
			return lanListenerIP(path.RemoteMultiaddr()).IsValid()
		}) {
			conn.wakeLANLocked(nil)
		}
	}
	ep.peerWork.Go(func() {
		ctx, cancel := context.WithCancel(parent)
		stop := context.AfterFunc(conn.ctx, cancel)
		defer func() { stop(); cancel() }()
		var syncing chan struct{}
		complete := func() {
			if syncing != nil {
				close(syncing)
				syncing = nil
			}
		}
		defer complete()
		listeners := initial
		for ; ctx.Err() == nil; complete() {
			if len(listeners) == 0 {
				select {
				case <-ctx.Done():
					return
				case <-reservations:
					ep.mu.Lock()
					reservations = ep.reservationsReady
					syncing, conn.relayNotice = conn.relayNotice, make(chan struct{})
					next := ep.relayHintsLocked()
					ep.mu.Unlock()
					if slices.Equal(advertised, next) {
						continue
					}
					advertised = next
					if len(next) == 0 || !link.ownShell(ctx, conn.id) || !link.directController(ctx, conn.id) {
						continue
					}
				case listeners = <-wake:
					if link.handler == nil {
						ep.mu.Lock()
						syncing, conn.relayPull = conn.relayPull, nil
						ep.mu.Unlock()
						if syncing != nil {
							listeners = nil // A queued LAN upgrade must not swallow a pull.
						}
					}
				}
			}
			if !link.isTrusted(conn.id) {
				return
			}
			info, err := conn.Info(ctx)
			if err != nil || info.Closed != nil {
				return
			}
			if len(listeners) == 0 || info.Route == "p2p" {
				bounded, expire := context.WithTimeout(ctx, livenessTimeout)
				peer, result, err := link.inspectPeer(bounded, conn.id, conn.openBi)
				if err == nil && link.compatible(peer) == nil {
					link.learnRelayHints(bounded, conn.id, result.Reply)
					if len(result.direct.Addrs) != 0 {
						link.learnListeners(bounded, result.direct)
					}
					listeners = result.Endpoint.LANListeners
				}
				expire()
			}
			complete() // The optional direct upgrade is not part of a handoff.
			if info.Route == "relay" && len(listeners) != 0 && link.isTrusted(conn.id) {
				conn.dialLAN(ctx, listeners)
			}
			listeners = nil
		}
	})
}

func (conn *libp2pConnection) dialLAN(ctx context.Context, listeners []string) {
	ep := conn.endpoint
	allowed := lanCandidates(listeners, ep.lanPrefixes())
	if len(allowed) == 0 || ctx.Err() != nil {
		return
	}
	if info, err := conn.Info(ctx); err != nil || info.Route != "relay" || info.Closed != nil {
		return
	}
	ep.dialLAN(ctx, conn.peer, conn.id, allowed)
}

func (ep *libp2pEndpoint) dialLAN(ctx context.Context, target peer.ID, expected protocol.NodeID, allowed []ma.Multiaddr) bool {
	bounded, cancel := context.WithTimeout(ctx, libp2pLANDialTimeout)
	defer cancel()
	release, ok := ep.gater.limitLANDial(target, allowed)
	if !ok {
		return false
	}
	defer release()
	ep.clearDialBackoff(target)
	dial := network.WithForceDirectDial(bounded, "Sailry LAN upgrade")
	ep.host.Peerstore().AddAddrs(target, allowed, libp2pLANDialTimeout)
	path, err := ep.host.Network().DialPeer(dial, target)
	// Route telemetry comes from live Swarm paths, never from a successful
	// dial return (which can reuse a concurrent connection).
	if err != nil || libp2pRouteOf(path) != "p2p" || path.Stat().Limited {
		return false
	}
	id, ok := libp2pNodeID(path)
	if !ok || id != expected || !slices.ContainsFunc(allowed, func(addr ma.Multiaddr) bool {
		return addr.Equal(path.RemoteMultiaddr()) || path.Stat().Direction == network.DirInbound && lanListenerIP(addr) == lanListenerIP(path.RemoteMultiaddr())
	}) {
		return false
	}
	slog.Debug("libp2p LAN direct path available")
	return true
}

func (conn *libp2pConnection) wakeLAN(listeners []string) {
	conn.endpoint.mu.Lock()
	defer conn.endpoint.mu.Unlock()
	conn.wakeLANLocked(listeners)
}

func (link *Link) watchConnectionLAN(parent context.Context, connection peertransport.Connection, listeners []string) {
	if conn, ok := connection.(*libp2pConnection); ok {
		if parent == nil {
			parent = conn.ctx
		}
		link.watchLAN(parent, conn, listeners)
	}
}
