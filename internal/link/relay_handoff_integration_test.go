//go:build integration && !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	ma "github.com/multiformats/go-multiaddr"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// The desktop must tell a controller on the retiring circuit where to
// reconnect before closing the only path that could carry the update.
func TestLibp2pRelayOnlyHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	relayA, counterA := startLibp2pTestRelay(t, 167)
	relayB, counterB := startLibp2pTestRelay(t, 168)
	phone := openLibp2pTestController(t, ctx, NetworkScope{Bind: "127.0.0.1:0", Internet: true}, filepath.Join(t.TempDir(), "phone"))
	id := libp2pTestIdentity(169)
	handler := &libp2pTestHandler{node: id.ID(), controller: phone.nodeID, subscriptions: make(chan *libp2pQuietSubscription, 2)}
	desktop := bindLibp2pTestNode(t, ctx, NetworkScope{Bind: "127.0.0.1:0", Relays: []string{relayA}}, id, handler)
	useLoopbackRelayHints(desktop, phone)
	address := pairLibp2pTest(t, ctx, desktop, phone, "relay", relayA)
	remote := phone.Remote(address)
	assertLibp2pTestReceipt(t, ctx, remote, id.ID())
	assertLibp2pTestRoute(t, ctx, remote, RouteRelay)
	stream, err := remote.Subscribe(ctx, protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	before := counterA.connects.Load()
	if before == 0 || len(address.Addrs) != 1 {
		t.Fatal("expected only the old circuit")
	}
	// Neither Identify nor a later peerstore refresh can make the
	// desktop's localhost listeners reachable to this controller.
	ep := phone.endpoint.(*libp2pEndpoint)
	release, ok := ep.gater.limitLANDial(libp2pTestPeerID(t, id.ID()), []ma.Multiaddr{nil})
	if !ok {
		t.Fatal("could not isolate the circuit")
	}
	defer release()
	if err := desktop.SelectNetwork(ctx, fixtureRelaySelection(relayB)); err != nil {
		t.Fatal(err)
	}
	latest := EndpointAddress{ID: address.ID, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"` + relayB + `/p2p-circuit"}`)}}
	if got := phone.currentAddress(address); !addressIncludes(got, latest) || addressIncludes(got, address) {
		t.Fatal("desktop cut the only circuit before the controller learned its replacement")
	}
	// The remote FIN is asynchronous. As in the client, reconnect on
	// the existing subscription's termination, not on the host's clock.
	loss, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	if _, err := stream.Next(loss); err == nil || loss.Err() != nil {
		t.Fatalf("old circuit did not release its subscriber: %v", err)
	}
	replacement, err := remote.Subscribe(ctx, protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatalf("subscribe via new relay: %v", err)
	}
	defer replacement.Close()
	assertLibp2pTestReceipt(t, ctx, remote, id.ID())
	assertLibp2pTestRoute(t, ctx, remote, RouteRelay)
	if counterA.connects.Load() != before || counterB.connects.Load() == 0 || handler.calls.Load() != 2 {
		t.Fatal("recovery did not use exactly the new route or replayed a command")
	}
}
