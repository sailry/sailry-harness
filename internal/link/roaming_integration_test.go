//go:build integration && !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ma "github.com/multiformats/go-multiaddr"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLibp2pRoamingSilentTCP(t *testing.T) {
	for _, scenario := range []string{"tcp", "relay", "idle-relay", "return-to-lan", "missed-event"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			path := scenario
			switch scenario {
			case "missed-event":
				path = "tcp"
			case "idle-relay", "return-to-lan":
				path = "relay"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			relay, counter := startLibp2pTestRelay(t, 1)
			phone := openLibp2pTestController(t, ctx, NetworkScope{Bind: "127.0.0.1:0", Internet: true}, filepath.Join(t.TempDir(), "phone"))
			identity := libp2pTestIdentity(41)
			handler := &libp2pTestHandler{
				node: identity.ID(), controller: phone.nodeID,
				subscriptions: make(chan *libp2pQuietSubscription, 1),
			}
			host := bindLibp2pTestNode(t, ctx, NetworkScope{Bind: "127.0.0.1:0", Relays: []string{relay}}, identity, handler)
			waitLibp2pTestAddress(t, ctx, host, "relay")
			offer, err := host.InviteForRole(ctx, PairingRemote)
			if err != nil {
				t.Fatal(err)
			}
			defer offer.Close()
			var ticket pairingTicket
			if err := json.Unmarshal([]byte(offer.Ticket()), &ticket); err != nil {
				t.Fatal(err)
			}
			lan := libp2pAddressHints(t, ticket.Address, "tcp")
			hints := libp2pAddressHints(t, ticket.Address, path)
			if len(hints) != 1 {
				t.Fatalf("expected one %s hint, got %s", path, hints)
			}
			// Proxy only the phone's first hop. A direct ticket keeps the real
			// circuit as fallback; a circuit-only ticket keeps the relay ID.
			proxied, roam := roamingTestProxy(t, hints[0], path == "relay")
			hints[0] = proxied
			if path == "tcp" {
				hints = append(hints, libp2pAddressHints(t, ticket.Address, "relay")...)
			}
			ticket.Address.Addrs = hints
			encoded, err := json.Marshal(ticket)
			if err != nil {
				t.Fatal(err)
			}
			address, err := phone.PairRemoteTicket(ctx, string(encoded))
			if err != nil {
				t.Fatal(err)
			}
			if err := offer.Paired(ctx); err != nil {
				t.Fatal(err)
			}
			remote := phone.Remote(address)
			assertLibp2pTestReceipt(t, ctx, remote, host.nodeID)
			subscription, err := remote.Subscribe(ctx, protocol.Topic{Kind: "node"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = subscription.Close() })
			assertLibp2pTestPhysicalPath(t, phone, host.nodeID, path)

			ep := phone.endpoint.(*libp2pEndpoint)
			dialer := ep.host
			peer := libp2pTestPeerID(t, host.nodeID)
			// Simulate an application that missed its Inspect deadline, but
			// whose transport still answers independently on this exact path.
			paths := dialer.Network().ConnsToPeer(peer)
			if len(paths) == 0 {
				t.Fatal("missing original path")
			}
			for _, p := range paths {
				probe, done := context.WithTimeout(ctx, 2*time.Second)
				silent := silentPath(probe, p)
				done()
				if silent || p.IsClosed() {
					t.Fatal("healthy path failed independent transport check")
				}
			}
			// Identify can repopulate the peerstore asynchronously, even after
			// ClearAddrs. Restrict the mock network, not the measured route.
			// Only the return scenario can reach the real direct listener.
			allowed := []ma.Multiaddr{nil}
			if scenario == "return-to-lan" {
				local, err := libp2pAddressInfo(EndpointAddress{ID: host.nodeID, Addrs: lan})
				if err != nil || len(local.Addrs) != 1 {
					t.Fatalf("invalid LAN fixture: %v", err)
				}
				allowed = local.Addrs
			}
			release, ok := ep.gater.limitLANDial(peer, allowed)
			if !ok {
				t.Fatal("could not constrain simulated direct reachability")
			}
			defer release()
			if scenario == "idle-relay" || scenario == "return-to-lan" {
				// An idle circuit can expire while the authenticated TCP
				// connection to the relay remains cached in the Swarm.
				if err := dialer.Network().ClosePeer(peer); err != nil {
					t.Fatal(err)
				}
				id, ok := libp2pCircuitRelay(paths[0].RemoteMultiaddr())
				if !ok || len(dialer.Network().ConnsToPeer(id)) == 0 {
					t.Fatal("expected the idle relay leg to survive circuit teardown")
				}
			}
			dialer.Peerstore().ClearAddrs(peer)
			before := counter.connects.Load()
			budget := 10 * time.Second
			if scenario == "missed-event" {
				budget += 2 * libp2pRTTProbePeriod
			}
			recovery, stop := context.WithTimeout(ctx, budget)
			defer stop()
			// The old subscription's read must actually terminate; a new
			// successful dial alone is insufficient for the client observer.
			lost := make(chan error, 1)
			go func() {
				_, err := subscription.Next(recovery)
				lost <- err
			}()
			start := time.Now()
			roam()
			if scenario != "missed-event" {
				if err := phone.NetworkChanged(recovery); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-lost:
				if err == nil {
					t.Fatal("unexpected update on silent stream")
				}
			case <-recovery.Done():
				t.Fatal("old subscription was not interrupted")
			}
			elapsed := time.Since(start)
			defer func() {
				if t.Failed() {
					t.Logf("NetworkChanged took %v; relay CONNECTs: %d -> %d", elapsed, before, counter.connects.Load())
				}
			}()
			if err := recovery.Err(); err != nil {
				t.Fatalf("network change exhausted recovery budget: %v", err)
			}
			if scenario == "return-to-lan" {
				// A bad idle leg must not delay a newly reachable direct route.
				address.Addrs = append(address.Addrs, lan...)
				local, cancel := context.WithTimeout(recovery, pathProbeTimeout)
				defer cancel()
				assertLibp2pTestReceipt(t, local, phone.Remote(address), host.nodeID)
				assertLibp2pTestPhysicalPath(t, phone, host.nodeID, "tcp")
			} else {
				assertLibp2pTestReceipt(t, recovery, remote, host.nodeID)
				assertLibp2pTestRoute(t, recovery, remote, RouteRelay)
				if after := counter.connects.Load(); after <= before {
					t.Fatalf("no fresh circuit after roaming: relay CONNECTs %d -> %d", before, after)
				}
			}
			if calls := handler.calls.Load(); calls != 2 {
				t.Fatalf("replayed command: got %d calls for two sends", calls)
			}
		})
	}
}

// roamingTestProxy blackholes the original TCP connection in both directions
// without a FIN or RST. Only the relay is reachable from the new network.
func roamingTestProxy(t *testing.T, raw json.RawMessage, relay bool) (json.RawMessage, func()) {
	t.Helper()
	var hint struct{ Libp2p string }
	if err := json.Unmarshal(raw, &hint); err != nil {
		t.Fatal(err)
	}
	port, err := ma.StringCast(hint.Libp2p).ValueForProtocol(ma.P_TCP)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var drop atomic.Bool
	var accepted atomic.Int32
	var workers sync.WaitGroup
	t.Cleanup(func() {
		_ = listener.Close()
		workers.Wait()
	})
	workers.Go(func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := (&net.Dialer{}).DialContext(t.Context(), "tcp4", "127.0.0.1:"+port)
			if err != nil {
				_ = client.Close()
				return
			}
			first := accepted.Add(1) == 1
			forward := func(src, dst net.Conn) {
				defer src.Close()
				defer dst.Close()
				stop := context.AfterFunc(t.Context(), func() { _ = src.Close() })
				defer stop()
				var buf [32 * 1024]byte
				for {
					n, err := src.Read(buf[:])
					if n > 0 && !(first && drop.Load()) {
						if _, err := dst.Write(buf[:n]); err != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}
			workers.Go(func() { forward(client, server) })
			workers.Go(func() { forward(server, client) })
		}
	})
	proxy := fmt.Sprintf("/tcp/%d", listener.Addr().(*net.TCPAddr).Port)
	hint.Libp2p = strings.Replace(hint.Libp2p, "/tcp/"+port, proxy, 1)
	proxied, err := json.Marshal(hint)
	if err != nil {
		t.Fatal(err)
	}
	return proxied, func() {
		if n := accepted.Load(); n != 1 {
			t.Fatalf("expected one TCP connection through proxy before roaming, got %d", n)
		}
		drop.Store(true)
		if !relay {
			_ = listener.Close()
		}
	}
}
