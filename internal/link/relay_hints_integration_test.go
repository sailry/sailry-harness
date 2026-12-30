//go:build integration && !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// These fixtures use only loopback relays, without making loopback a
// permissible remote-supplied destination in any production configuration.
func useLoopbackRelayHints(links ...*Link) {
	for _, link := range links {
		link.endpoint.(*libp2pEndpoint).relayHintScope = netip.Addr.IsLoopback
	}
}

func awaitLANAddress(t *testing.T, ctx context.Context, node *Link, want EndpointAddress) EndpointAddress {
	t.Helper()
	for {
		changed := node.peersChanged()
		peers, err := node.Peers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(peers) == 1 && addressIncludes(peers[0], want) {
			return peers[0]
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("no authenticated listener update: %v, want %s", peers, want.Addrs)
		}
	}
}

func TestLibp2pControllerLearnsRelayChangesBeforeSwitchingNetworks(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	phoneScope := NetworkScope{Bind: "[::1]:0", Internet: true}
	phoneDir := filepath.Join(root, "phone")
	phone := openLibp2pTestController(t, ctx, phoneScope, phoneDir)
	openDesktop := func(scope NetworkScope) *Link {
		t.Helper()
		identity, store, err := openControllerStore(filepath.Join(root, "desktop"))
		if err != nil {
			t.Fatal(err)
		}
		desktop, err := Bind(ctx, EndpointOptions{
			Identity: identity, Scope: scope, Peers: store,
			Handler: &libp2pTestHandler{node: identity.ID(), controller: phone.nodeID},
		})
		if err != nil {
			_ = store.Close()
			t.Fatal(err)
		}
		desktop.controller = store
		t.Cleanup(func() { _ = desktop.Close() })
		return desktop
	}
	desktop := openDesktop(phoneScope)
	useLoopbackRelayHints(desktop, phone)
	offer, err := desktop.InviteForRole(ctx, PairingRemote)
	if err != nil {
		t.Fatal(err)
	}
	defer offer.Close()
	address, err := phone.PairRemoteTicket(ctx, offer.Ticket())
	if err != nil {
		t.Fatal(err)
	}
	if err := offer.Paired(ctx); err != nil {
		t.Fatal(err)
	}
	if len(libp2pAddressHints(t, address, "relay")) != 0 {
		t.Fatal("direct-only pair unexpectedly had a relay")
	}
	assertLibp2pTestReceipt(t, ctx, phone.Remote(address), desktop.nodeID)
	relayA, counterA := startLibp2pTestRelay(t, 165)
	relayB, counterB := startLibp2pTestRelay(t, 166)
	change := func(relay string) EndpointAddress {
		t.Helper()
		if err := desktop.SelectNetwork(ctx, fixtureRelaySelection(relay)); err != nil {
			t.Fatal(err)
		}
		want := EndpointAddress{ID: address.ID, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"` + relay + `/p2p-circuit"}`)}}
		// No manual Inspect/NetworkChanged on the phone, and no reboot yet.
		updated := awaitLANAddress(t, ctx, phone, want)
		if len(libp2pAddressHints(t, updated, "relay")) != 1 || !addressIncludes(updated, address) {
			t.Fatal("relay refresh retained a retired route or lost the direct listeners")
		}
		return updated
	}
	first := change(relayA)
	oldRemote := phone.Remote(first)
	latest := change(relayB)
	if got := phone.currentAddress(first); !addressIncludes(got, latest) || addressIncludes(got, first) {
		t.Fatal("the original Remote can still resurrect a retired circuit")
	}
	if counterA.connects.Load() != 0 || counterB.connects.Load() != 0 || phone.NetworkSelection().Kind != "direct" {
		t.Fatal("learning must neither dial nor configure a new relay")
	}
	if err := desktop.Close(); err != nil {
		t.Fatal(err)
	}
	// The original listeners are gone; only the new relay can work.
	desktop = openDesktop(NetworkScope{Bind: "127.0.0.1:0", Relays: []string{relayB}})
	if err := desktop.Online(ctx); err != nil {
		t.Fatal(err)
	}
	assertLibp2pTestReceipt(t, ctx, oldRemote, desktop.nodeID)
	assertLibp2pTestRoute(t, ctx, oldRemote, RouteRelay)
	if err := phone.Close(); err != nil {
		t.Fatal(err)
	}
	phone = openLibp2pTestController(t, ctx, phoneScope, phoneDir)
	peers, err := phone.Peers(ctx)
	if err != nil || len(peers) != 1 || !addressIncludes(peers[0], latest) || addressIncludes(peers[0], first) {
		t.Fatal("controller restart lost the latest authenticated circuit")
	}
	assertLibp2pTestReceipt(t, ctx, phone.Remote(peers[0]), desktop.nodeID)
	assertLibp2pTestRoute(t, ctx, phone.Remote(peers[0]), RouteRelay)
	if counterA.connects.Load() != 0 || counterB.connects.Load() < 2 {
		t.Fatal("expected both recoveries to use only the new circuit")
	}
}
