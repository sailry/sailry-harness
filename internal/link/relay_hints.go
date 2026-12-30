//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

// A relay hint is a confirmed circuit, not a network selection. Use the
// authenticated relay leg's IP, never a remote-controlled DNS name that could
// resolve to a different (possibly local) address on the controller.
func (ep *libp2pEndpoint) relayHintsLocked() []string {
	var hints []string
	now := time.Now()
	for _, relay := range ep.activeRelays {
		if !relay.live(now) {
			continue
		}
		base := relay.leg.RemoteMultiaddr()
		if libp2pDirectAddr(base, false) && ep.eligibleRelayAddress(base) {
			hints = append(hints, ma.Join(base, relay.spec.circuit[len(relay.spec.circuit)-2:]).String())
		}
	}
	return hints
}

// The watchers run concurrently. A missing or legacy peer cannot hold a
// network change open beyond one shared inspection budget.
func (ep *libp2pEndpoint) waitRelaySync(ctx context.Context, notices ...<-chan struct{}) {
	if len(notices) == 0 {
		return
	}
	timer := time.NewTimer(livenessTimeout)
	defer timer.Stop()
	for _, done := range notices {
		select {
		case <-done:
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		case <-ep.ctx.Done():
			return
		}
	}
}

// Only a directly paired controller can ask its execution host for routes.
// A reverse Inspect from that host merely wakes our own authenticated pull;
// it cannot install a path or initiate a new dial.
func (link *Link) inspectRelayHints(ctx context.Context, peer protocol.NodeID, hasNode bool, reply *wire.Endpoint) {
	ep, ok := link.endpoint.(*libp2pEndpoint)
	if !ok || !link.isTrusted(peer) {
		return
	}
	if link.handler == nil {
		if !hasNode || link.NetworkSelection() == nil || !link.directHost(ctx, peer) {
			return
		}
		ep.mu.Lock()
		var receiver *libp2pConnection
		for conn := range ep.connections {
			if conn.id == peer && conn.alpn == libp2pNodeALPN && conn.lanWake != nil {
				receiver = conn
				if !conn.incoming {
					break
				}
			}
		}
		var pull chan struct{}
		if receiver != nil {
			// On a circuit, the host may be about to tear down our only
			// path. Let the watcher pull and persist before we answer it.
			if receiver.route == "relay" {
				if receiver.relayPull == nil {
					receiver.relayPull = make(chan struct{})
				}
				pull = receiver.relayPull
			}
			receiver.wakeLANLocked(nil)
		}
		ep.mu.Unlock()
		if pull != nil {
			ep.waitRelaySync(ctx, pull)
		}
		return
	}
	if hasNode || !link.directController(ctx, peer) {
		return
	}
	ep.mu.Lock()
	reply.RelayHints = ep.relayHintsLocked()
	ep.mu.Unlock()
}

func (link *Link) learnRelayHints(ctx context.Context, peer protocol.NodeID, reply wire.Reply) {
	if reply.Endpoint == nil || len(reply.Endpoint.RelayHints) == 0 {
		return
	}
	link.trustUpdate.Lock()
	defer link.trustUpdate.Unlock()
	link.learnRelayHintsLocked(ctx, peer, reply)
}

// All callers have checked the stream's Node identity. Recheck membership
// under trustUpdate so a late reply cannot recreate a removed relationship.
func (link *Link) learnRelayHintsLocked(ctx context.Context, peer protocol.NodeID, reply wire.Reply) {
	endpoint := reply.Endpoint
	if ctx.Err() != nil || link.ctx.Err() != nil || link.handler != nil || reply.Kind != wire.ReplyEndpoint || endpoint == nil ||
		len(endpoint.RelayHints) == 0 || len(endpoint.RelayHints) > wire.MaxRelayHints ||
		!endpoint.Execution || endpoint.HasNode == nil || !*endpoint.HasNode ||
		endpoint.Protocol == nil || *endpoint.Protocol != protocol.VERSION || !link.isTrusted(peer) {
		return
	}
	kind, classified := link.peerKinds.Load(peer)
	if !classified || !kind.(bool) || !link.directHost(ctx, peer) {
		return
	}
	link.mu.RLock()
	old := link.addresses[peer]
	managed := link.selection != nil
	link.mu.RUnlock()
	if !managed || len(old.Addrs) == 0 {
		return
	}
	updated := link.refreshedRelayAddress(old, endpoint.RelayHints)
	if addressIncludes(old, updated) && addressIncludes(updated, old) {
		return
	}
	if err := link.rememberLocked(ctx, updated); err != nil && ctx.Err() == nil {
		slog.Debug("Could not save authenticated relay hints", "reason", linkFailureReason(err))
	}
}

func isCircuitHint(hint json.RawMessage) bool {
	var value struct{ Libp2p string }
	return json.Unmarshal(hint, &value) == nil && strings.HasSuffix(value.Libp2p, "/p2p-circuit")
}

// A Remote's address is a frozen snapshot. Once we have a newer reservation
// set, do not let a retired relay race it on the next dial. An explicit
// CandidateAddress extends the current set and keeps its fallback candidates.
func currentDialHints(address, remembered EndpointAddress) EndpointAddress {
	if slices.ContainsFunc(address.Addrs, isCircuitHint) && slices.ContainsFunc(remembered.Addrs, isCircuitHint) && !addressIncludes(address, remembered) {
		address.Addrs = slices.DeleteFunc(slices.Clone(address.Addrs), isCircuitHint)
	}
	return address
}

func (link *Link) refreshedRelayAddress(old EndpointAddress, hints []string) EndpointAddress {
	if len(hints) == 0 || len(hints) > wire.MaxRelayHints {
		return old
	}
	local, err := libp2pAddressInfo(EndpointAddress{ID: link.nodeID})
	if err != nil {
		return old
	}
	previous, err := libp2pAddressInfo(old)
	if err != nil {
		return old
	}
	var circuits []ma.Multiaddr
	ep, _ := link.endpoint.(*libp2pEndpoint)
	for _, hint := range hints {
		if len(hint) > libp2pMaxHintBytes {
			return old
		}
		addr, err := ma.NewMultiaddr(hint)
		if err != nil || addr.String() != hint {
			return old
		}
		id, ok := libp2pCircuitRelay(addr)
		if !ok || id == local.ID || id == previous.ID || !ep.eligibleRelayAddress(addr) {
			return old
		}
		for _, previous := range circuits {
			if relay, _ := libp2pCircuitRelay(previous); id == relay {
				return old
			}
		}
		// An invitation may have supplied DNS. Preserve that approved name
		// across IP changes of the same relay and transport.
		for _, known := range previous.Addrs {
			if relay, ok := libp2pCircuitRelay(known); ok && relay == id && known[1:].Equal(addr[1:]) {
				switch known[0].Protocol().Code {
				case ma.P_DNS, ma.P_DNS4, ma.P_DNS6:
					addr = known
				}
			}
		}
		circuits = append(circuits, addr)
	}
	updated := encodeLibp2pAddress(old.ID, circuits, nil)
	for _, hint := range old.Addrs {
		if !isCircuitHint(hint) && len(updated.Addrs) < libp2pMaxHints {
			updated.Addrs = append(updated.Addrs, hint)
		}
	}
	return updated
}

func (ep *libp2pEndpoint) eligibleRelayAddress(addr ma.Multiaddr) bool {
	if addr[0].Protocol().Code != ma.P_IP4 && addr[0].Protocol().Code != ma.P_IP6 {
		return false
	}
	ip, err := netip.ParseAddr(addr[0].Value())
	if err != nil || ip.Is4In6() {
		return false
	}
	if ep != nil && ep.relayHintScope != nil {
		return ep.relayHintScope(ip)
	}
	// manet considers NAT64 prefixes public, but they can translate to a
	// private destination. Allow only native allocated IPv6 unicast space.
	return (ip.Is4() || netip.MustParsePrefix("2000::/3").Contains(ip)) && manet.IsPublicAddr(addr)
}
