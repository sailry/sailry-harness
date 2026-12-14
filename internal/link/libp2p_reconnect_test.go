//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/net/swarm"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLibp2pDialRankerPlacesRelayWithinPerPeerLimit(t *testing.T) {
	relay := ma.StringCast("/ip4/198.51.100.10/tcp/4001/p2p/12D3KooWDpJ7As7BWAwRMfu1VU2WCqNjvq387JEYKDBj4kx6nXTN/p2p-circuit")
	addrs := []ma.Multiaddr{relay}
	for i := 1; i <= 6; i++ {
		addrs = append(addrs,
			ma.StringCast("/ip4/172.31.192."+string(rune('0'+i))+"/udp/41000/quic-v1"),
			ma.StringCast("/ip4/172.31.192."+string(rune('0'+i))+"/tcp/41000"),
		)
	}
	ranked := libp2pDialRanker(addrs)
	var relayDelay time.Duration
	foundRelay := false
	earlierDirect := 0
	for _, entry := range ranked {
		if entry.Addr.Equal(relay) {
			relayDelay = entry.Delay
			foundRelay = true
		}
	}
	if !foundRelay {
		t.Fatal("relay address missing from ranked result")
	}
	if relayDelay != libp2pRelayDialDelay {
		t.Fatalf("relay delay = %v, want %v", relayDelay, libp2pRelayDialDelay)
	}
	for _, entry := range ranked {
		if !entry.Addr.Equal(relay) && entry.Delay <= relayDelay {
			earlierDirect++
		}
	}
	if earlierDirect > 4 {
		t.Fatalf("%d direct addresses scheduled at or before relay; want <= 4 to stay inside per-peer limit", earlierDirect)
	}

	relayOnly := libp2pDialRanker([]ma.Multiaddr{relay})
	if len(relayOnly) != 1 || relayOnly[0].Delay != 0 {
		t.Fatalf("relay-only ranking = %+v, want single immediate dial", relayOnly)
	}
}

func TestEncodeLibp2pAddressOmitsLoopbackWhenNonLoopbackPresent(t *testing.T) {
	id := protocol.NodeID{1, 2, 3}
	lan := ma.StringCast("/ip4/10.0.0.233/tcp/40001")
	loop := ma.StringCast("/ip4/127.0.0.1/tcp/40001")

	mixed := encodeLibp2pAddress(id, nil, []ma.Multiaddr{lan, loop})
	if len(mixed.Addrs) != 1 {
		t.Fatalf("expected only non-loopback address, got %v", mixed.Addrs)
	}
	var hint struct{ Libp2p string }
	if err := json.Unmarshal(mixed.Addrs[0], &hint); err != nil || hint.Libp2p != lan.String() {
		t.Fatalf("unexpected hint: %s (%v)", mixed.Addrs[0], err)
	}

	loopOnly := encodeLibp2pAddress(id, nil, []ma.Multiaddr{loop})
	if len(loopOnly.Addrs) != 1 {
		t.Fatalf("expected loopback fallback when no non-loopback address exists, got %v", loopOnly.Addrs)
	}
}

func TestLibp2pEndpointAddressUsesLanInterfacesAndClearsBackoff(t *testing.T) {
	var secret [32]byte
	secret[0] = 7
	raw, err := newLibp2pEndpoint(t.Context(), secret, ":0", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	ep := raw.(*libp2pEndpoint)
	ep.lanInterfaces = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.IPv4(10, 0, 99, 42), Mask: net.CIDRMask(24, 32)},
		}, nil
	}
	addr, err := ep.Address(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range addr.Addrs {
		var hint struct{ Libp2p string }
		if json.Unmarshal(entry, &hint) == nil && len(hint.Libp2p) > 0 {
			if parsed, err := ma.NewMultiaddr(hint.Libp2p); err == nil {
				if ip, err := parsed.ValueForProtocol(ma.P_IP4); err == nil && ip == "10.0.99.42" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("expected Address to resolve wildcard listener using lanInterfaces, got %v", addr.Addrs)
	}

	sw, ok := ep.host.Network().(*swarm.Swarm)
	if !ok {
		t.Fatal("expected *swarm.Swarm network")
	}
	target := peer.ID("12D3KooWDpJ7As7BWAwRMfu1VU2WCqNjvq387JEYKDBj4kx6nXTN")
	badAddr := ma.StringCast("/ip4/10.0.0.2/tcp/4001")
	sw.Backoff().AddBackoff(target, badAddr)
	if !sw.Backoff().Backoff(target, badAddr) {
		t.Fatal("expected target to be backed off before clear")
	}
	ep.clearDialBackoff(target)
	if sw.Backoff().Backoff(target, badAddr) {
		t.Fatal("expected clearDialBackoff to clear target backoff")
	}
}

func TestWatchConnectionWakesOnPublishedConnectionWhileDialInFlight(t *testing.T) {
	peerID := protocol.NodeID{9, 8, 7}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	slotCtx, slotCancel := context.WithCancel(ctx)
	defer slotCancel()
	slot := &outgoingSlot{
		dial:   make(chan struct{}, 1), // empty == dial already in flight
		ctx:    slotCtx,
		cancel: slotCancel,
	}
	l := &Link{
		ctx:      ctx,
		cancel:   cancel,
		outgoing: map[protocol.NodeID]*outgoingSlot{peerID: slot},
	}
	remote := &Remote{link: l, address: EndpointAddress{ID: peerID}}
	updates := make(chan ConnectionInfo, 4)
	watchCtx, watchCancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- remote.WatchConnection(watchCtx, func(info ConnectionInfo) {
			select {
			case updates <- info:
			case <-watchCtx.Done():
			}
		})
	}()
	// Consume initial empty info.
	<-updates

	// Publish a live telemetry state while slot.dial is still held.
	route := Route("p2p")
	telemetry := &connectionTelemetry{
		value:   ConnectionInfo{Route: &route},
		changed: make(chan struct{}),
		cancel:  func() {},
		done:    make(chan struct{}),
	}
	slot.mu.Lock()
	slot.telemetry = telemetry
	slot.mu.Unlock()
	l.notifyConnChanged()

	select {
	case info := <-updates:
		if info.Route == nil || *info.Route != Route("p2p") {
			t.Fatalf("got route %+v, want p2p", info)
		}
	case <-time.After(time.Second):
		t.Fatal("WatchConnection did not wake promptly after publishConnection")
	}
	watchCancel()
	<-done
	_ = peertransport.ConnectionInfo{}
}
