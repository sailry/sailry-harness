//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"slices"

	"github.com/libp2p/go-libp2p/core/network"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"
)

// On a direct connection disclose only listeners on the interface the peer
// can already see. A circuit has no such interface and needs upgrade hints.
func (ep *libp2pEndpoint) inspectListeners(stream contextStream) []string {
	if relayInspectStream(stream) {
		return ep.lanListeners()
	}
	s, ok := stream.(*libp2pStream)
	if !ok || s.raw.Protocol() != libp2pProtocol(libp2pNodeALPN) {
		return nil
	}
	path := s.raw.Conn()
	remote := lanListenerIP(path.RemoteMultiaddr())
	if !remote.IsValid() || len(path.LocalMultiaddr()) == 0 {
		return nil
	}
	local, err := netip.ParseAddr(path.LocalMultiaddr()[0].Value())
	if err != nil {
		return nil
	}
	// A wildcard QUIC socket can report the unspecified address. In that
	// case use the interface facing the peer, never an unrelated subnet.
	prefixes := slices.DeleteFunc(ep.lanPrefixes(), func(p netip.Prefix) bool {
		return !p.Contains(remote) || !local.IsUnspecified() && local != p.Addr()
	})
	return ep.listenersOn(prefixes)
}

// Learn from the actual authenticated inspection stream, not the requested
// dial list. Swarm may reuse a different path. On an inbound path the remote
// source port is ephemeral; only the peer's own listening ports are useful.
func (link *Link) directListeners(stream contextStream, listeners []string) EndpointAddress {
	s, ok := stream.(*libp2pStream)
	ep, live := link.endpoint.(*libp2pEndpoint)
	if !ok || !live || len(listeners) == 0 || s.raw.Protocol() != libp2pProtocol(libp2pNodeALPN) {
		return EndpointAddress{}
	}
	path := s.raw.Conn()
	remote := lanListenerIP(path.RemoteMultiaddr())
	if !remote.IsValid() || path.Stat().Limited || path.IsClosed() {
		return EndpointAddress{}
	}
	id, ok := libp2pNodeID(path)
	if !ok {
		return EndpointAddress{}
	}
	verified := lanCandidates(listeners, ep.lanPrefixes())
	verified = slices.DeleteFunc(verified, func(addr ma.Multiaddr) bool { return lanListenerIP(addr) != remote })
	if len(verified) == 0 || path.Stat().Direction == network.DirOutbound && !slices.ContainsFunc(verified, path.RemoteMultiaddr().Equal) {
		return EndpointAddress{}
	}
	return encodeLibp2pAddress(id, nil, verified)
}

// Replace stale private listeners of the same address family. Keep independent
// routes (especially a working relay), without growing on every DHCP change.
func refreshedLANAddress(old, fresh EndpointAddress) EndpointAddress {
	info, err := libp2pAddressInfo(fresh)
	if err != nil || len(info.Addrs) == 0 {
		return old
	}
	ip := lanListenerIP(info.Addrs[0])
	if !ip.IsValid() {
		return old
	}
	var circuits, other []json.RawMessage
	for _, hint := range old.Addrs {
		var item struct{ Libp2p string }
		if json.Unmarshal(hint, &item) != nil || item.Libp2p == "" {
			other = append(other, hint)
			continue
		}
		addr, _ := ma.NewMultiaddr(item.Libp2p)
		if _, ok := libp2pCircuitRelay(addr); ok {
			circuits = append(circuits, hint)
			continue
		}
		if libp2pDirectAddr(addr, false) && (manet.IsIPLoopback(addr) || lanListenerIP(addr).BitLen() == ip.BitLen()) {
			continue
		}
		other = append(other, hint)
	}
	all := append(append(circuits, fresh.Addrs...), other...)
	return EndpointAddress{ID: fresh.ID, Addrs: all[:min(len(all), libp2pMaxHints)]}
}

func (link *Link) learnListenersLocked(ctx context.Context, fresh EndpointAddress) {
	link.mu.RLock()
	old := link.addresses[fresh.ID]
	link.mu.RUnlock()
	if ctx.Err() != nil || addressIncludes(old, fresh) || !link.isTrusted(fresh.ID) {
		return
	}
	if !link.directHost(ctx, fresh.ID) && !link.directController(ctx, fresh.ID) {
		return
	}
	updated := refreshedLANAddress(old, fresh)
	if !addressIncludes(updated, fresh) {
		return
	}
	if err := link.rememberLocked(ctx, updated); err != nil {
		if ctx.Err() == nil {
			slog.Debug("Could not save authenticated LAN listeners", "error", err)
		}
	}
}
