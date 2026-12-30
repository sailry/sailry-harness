//go:build !sailry_no_remote

package link

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/libp2p/go-libp2p/core/connmgr"
	lpcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	ma "github.com/multiformats/go-multiaddr"
)

type renewalHost struct {
	livenessHost
	attempts     []time.Time
	stallDial    bool
	stallRenewal bool
}

func (h *renewalHost) Connect(ctx context.Context, _ peer.AddrInfo) error {
	h.attempts = append(h.attempts, time.Now())
	if h.stallDial || h.stallRenewal && len(h.attempts) > 1 {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}
func (*renewalHost) ID() peer.ID { return "local" }
func (*renewalHost) Addrs() []ma.Multiaddr {
	return []ma.Multiaddr{ma.StringCast("/ip4/127.0.0.1/tcp/4001")}
}
func (*renewalHost) ConnManager() connmgr.ConnManager { return &connmgr.NullConnMgr{} }
func (*renewalHost) Peerstore() peerstore.Peerstore   { return renewalStore{} }

type renewalStore struct{ peerstore.Peerstore }

func (renewalStore) AddAddrs(peer.ID, []ma.Multiaddr, time.Duration) {}

type renewalLeg struct {
	livenessPath
	ep *libp2pEndpoint
}

func (leg *renewalLeg) Close() error {
	leg.closed = true
	leg.ep.pathChanged(leg.peer, leg)
	return nil
}

type renewalStream struct {
	*libp2pPipeStream
	leg *renewalLeg
}

func (s *renewalStream) Conn() network.Conn        { return s.leg }
func (*renewalStream) SetDeadline(time.Time) error { return nil }

// Losing a route while asleep need not close the TCP socket. A fresh
// invitation and a network change must not report the old lease as ready.
func TestRelayReadinessRequiresFreshReservation(t *testing.T) {
	for _, trigger := range []string{"network", "invitation", "expired", "reselect"} {
		t.Run(trigger, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				spec, err := parseLibp2pRelay(fixtureRelayTCP)
				if err != nil {
					t.Fatal(err)
				}
				relay := &libp2pRelay{spec: spec, leg: &livenessPath{}, expires: time.Now().Add(time.Hour), wake: make(chan struct{}, 1)}
				ep := &libp2pEndpoint{ctx: t.Context(), host: &renewalHost{}, activeRelays: []*libp2pRelay{relay}, reservations: map[*libp2pRelay]struct{}{relay: {}}, reservationsReady: make(chan struct{}), relayUpdate: make(chan struct{}, 1)}
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				relay.verified = time.Now()
				switch trigger {
				case "network":
					err = ep.NetworkChange(ctx)
				case "invitation":
					relay.verified = time.Now().Add(-time.Minute)
					err = ep.Online(ctx)
				case "expired":
					relay.expires = time.Now().Add(-time.Second)
					err = ep.Online(ctx)
				case "reselect":
					err = ep.SetRelays(ctx, []string{fixtureRelayTCP})
				}
				if !errors.Is(err, context.DeadlineExceeded) || len(relay.wake) != 1 || len(liveLibp2pRelays(ep.activeRelays)) != 0 {
					t.Fatalf("unconfirmed circuit remained available: err=%v refresh=%d live=%t", err, len(relay.wake), relay.live(time.Now()))
				}
			})
		})
	}
}

func TestRelayInvitationDoesNotFallBackToLANWhileRefreshing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		link := newFixtureLink(t)
		link.timeout = context.WithTimeout
		spec, err := parseLibp2pRelay(fixtureRelayTCP)
		if err != nil {
			t.Fatal(err)
		}
		relay := &libp2pRelay{spec: spec, leg: &livenessPath{}, expires: time.Now().Add(time.Hour), verified: time.Now(), wake: make(chan struct{}, 1)}
		ep := &libp2pEndpoint{id: link.nodeID, ctx: t.Context(), host: &renewalHost{}, activeRelays: []*libp2pRelay{relay}, reservationsReady: make(chan struct{})}
		link.endpoint = ep
		ep.lanInterfaces = func() ([]net.Addr, error) {
			// Route changes during local address discovery.
			ep.mu.Lock()
			relay.refresh()
			ep.mu.Unlock()
			return nil, nil
		}
		if invitation, err := link.Invite(t.Context()); err == nil || invitation != nil || len(relay.wake) != 1 {
			t.Fatal("advertised a LAN-only invitation while waiting for the configured relay")
		}
	})
}

func TestRelayReadinessUsesOneFreshCircuit(t *testing.T) {
	old, err := parseLibp2pRelay(fixtureRelayTCP)
	if err != nil {
		t.Fatal(err)
	}
	current, err := parseLibp2pRelay(fixtureRelayQUIC)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	stale := &libp2pRelay{spec: old, leg: &livenessPath{}, expires: now.Add(time.Hour), verified: now.Add(-time.Minute), wake: make(chan struct{}, 1)}
	fresh := &libp2pRelay{spec: current, leg: &livenessPath{}, expires: now.Add(time.Hour), verified: now, wake: make(chan struct{}, 1)}
	ep := &libp2pEndpoint{ctx: t.Context(), activeRelays: []*libp2pRelay{stale, fresh}, reservationsReady: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for range 3 {
		ready, err := ep.readyRelays(ctx)
		if err != nil || len(ready) != 1 || !ready[0].Equal(current.circuit) || len(fresh.wake) != 0 || len(stale.wake) != 1 {
			t.Fatalf("one recent reservation should suffice: %v, %v", ready, err)
		}
		if stale.leg.IsClosed() {
			t.Fatal("refresh closed a potentially usable leg")
		}
	}
}

func TestExpiredReservationKeepsUnrelatedLegs(t *testing.T) {
	for _, scenario := range []string{"cancelled", "retired", "replaced"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			old, current := &livenessPath{}, &livenessPath{}
			relay := &libp2pRelay{leg: old}
			ep := &libp2pEndpoint{activeRelays: []*libp2pRelay{relay}, reservationsReady: make(chan struct{})}
			switch scenario {
			case "cancelled":
				cancel()
			case "retired":
				ep.activeRelays = nil
			case "replaced":
				relay.leg = current
			}
			before := relay.leg
			ep.expireRelayLeg(ctx, relay, old, nil)
			if old.closed || current.closed || relay.leg != before {
				t.Fatal("expired an unrelated relay connection")
			}
		})
	}
}

func TestRelayRenewalTimeoutKeepsBackoff(t *testing.T) {
	for _, stage := range []string{"dial", "open", "reserve"} {
		t.Run(stage, func(t *testing.T) { testRelayRenewalTimeout(t, stage) })
	}
}

func testRelayRenewalTimeout(t *testing.T, stage string) {
	synctest.Test(t, func(t *testing.T) {
		buf := captureLinkReports(t)
		id := libp2pTestIdentity(31).ID()
		key, err := lpcrypto.UnmarshalEd25519PublicKey(id[:])
		if err != nil {
			t.Fatal(err)
		}
		remote, err := peer.IDFromPublicKey(key)
		if err != nil {
			t.Fatal(err)
		}
		addr := ma.StringCast("/ip4/127.0.0.1/tcp/4001")
		leg := &renewalLeg{livenessPath: livenessPath{addr: addr, peer: remote, key: key}}
		host := &renewalHost{stallDial: stage == "dial"}
		if stage == "reserve" {
			left, _ := libp2pPipePair(t) // The relay never answers the renewal.
			host.next = &renewalStream{left, leg}
		}
		relay := &libp2pRelay{
			spec: libp2pRelaySpec{info: peer.AddrInfo{ID: remote, Addrs: []ma.Multiaddr{addr}}},
			leg:  leg, expires: time.Now().Add(time.Hour), wake: make(chan struct{}, 1), done: make(chan struct{}),
		}
		ep := &libp2pEndpoint{ctx: t.Context(), host: host, activeRelays: []*libp2pRelay{relay},
			reservations: map[*libp2pRelay]struct{}{relay: {}}, reservationsReady: make(chan struct{})}
		leg.ep = ep
		ctx, cancel := context.WithCancel(t.Context())
		ep.relayWork.Add(1)
		go ep.maintainRelay(ctx, relay)
		// Wait for the retry, then join the worker before inspecting either
		// the endpoint or the log. Fake time alone does not synchronize reads.
		time.Sleep(ioTimeout + time.Second)
		synctest.Wait()
		cancel()
		ep.relayWork.Wait()
		if !leg.closed || relay.live(time.Now()) || !strings.Contains(buf.String(), `"reason":"timeout"`) {
			t.Fatalf("stale relay was not retired and reported: %s", buf.String())
		}
		if len(host.attempts) != 2 || host.attempts[1].Sub(host.attempts[0]) != ioTimeout+time.Second || strings.Contains(buf.String(), "relay_disconnect") {
			t.Fatalf("expected a single retry after backoff, attempts %v, %s", host.attempts, buf.String())
		}
	})
}
