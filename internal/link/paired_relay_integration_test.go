//go:build integration && !sailry_no_remote

package link

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLibp2pPairedRelayRecoveryAfterDirectPairing(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	open := func(t *testing.T, scope NetworkScope) (*Link, *Link) {
		t.Helper()
		controller := openLibp2pTestController(t, ctx, scope, filepath.Join(root, "controller"))
		identity, store, err := openControllerStore(filepath.Join(root, "host"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		host, err := Bind(ctx, EndpointOptions{
			Identity: identity, Scope: scope, Peers: store,
			Handler: &libp2pTestHandler{node: identity.ID(), controller: controller.nodeID},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = host.Close() })
		return host, controller
	}

	relay, counter := startLibp2pTestRelay(t, 73)
	// Model a legacy direct-only pair: neither side ever had a live relay
	// during this session. Both configure it while disconnected on restart.
	// Change loopback families on restart so no old listener can still work,
	// even if the OS immediately reuses an ephemeral port.
	if !t.Run("pair_direct", func(t *testing.T) {
		host, controller := open(t, NetworkScope{Bind: "[::1]:0", Internet: true})
		offer, err := host.InviteForRole(ctx, PairingRemote)
		if err != nil {
			t.Fatal(err)
		}
		defer offer.Close()
		address, err := controller.PairRemoteTicket(ctx, offer.Ticket())
		if err != nil {
			t.Fatal(err)
		}
		if err := offer.Paired(ctx); err != nil {
			t.Fatal(err)
		}
		assertLibp2pTestReceipt(t, ctx, controller.Remote(address), host.nodeID)
	}) {
		return
	}

	host, controller := open(t, NetworkScope{Bind: "127.0.0.1:0", Relays: []string{relay}})
	storedDirect := func(node *Link) EndpointAddress {
		t.Helper()
		peers, err := node.Peers(ctx)
		if err != nil || len(peers) != 1 || len(peers[0].Addrs) == 0 || len(libp2pAddressHints(t, peers[0], "relay")) != 0 {
			t.Fatalf("expected only the original direct peer address: %v, %v", peers, err)
		}
		return peers[0]
	}
	for _, node := range []*Link{host, controller} {
		if err := node.Online(ctx); err != nil {
			t.Fatal(err)
		}
	}
	address := storedDirect(controller)
	if address.ID != host.nodeID || storedDirect(host).ID != controller.nodeID {
		t.Fatal("restart lost the original pairing")
	}
	// The first ordinary request after restart must recover without a network
	// change notification, a new ticket or an explicit address update.
	before := counter.connects.Load()
	remote := controller.Remote(address)
	assertLibp2pTestReceipt(t, ctx, remote, host.nodeID)
	assertLibp2pTestRoute(t, ctx, remote, RouteRelay)
	if counter.connects.Load() <= before {
		t.Fatal("recovery did not use the configured relay")
	}
	if err := controller.SetTrust(ctx, host.nodeID, false); err != nil {
		t.Fatal(err)
	}
	before = counter.connects.Load()
	if _, err := controller.Inspect(ctx, address); faultValue(err).Code != protocol.ErrorCodePermissionDenied || counter.connects.Load() != before {
		t.Fatalf("revoked peer was eligible for recovery: %v", err)
	}
}
