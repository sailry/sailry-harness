//go:build !sailry_no_remote

package link

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	lpcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/pb"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/util"
)

func TestRelayHandoffSharesOneBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ep := &libp2pEndpoint{ctx: ctx}
		first, missing := make(chan struct{}), make(chan struct{})
		time.AfterFunc(livenessTimeout/2, func() { close(first) })
		started := time.Now()
		ep.waitRelaySync(t.Context(), first, missing, missing)
		if elapsed := time.Since(started); elapsed != livenessTimeout {
			t.Fatalf("handoff waited %v for a missing peer", elapsed)
		}
		started = time.Now()
		cancel()
		ep.waitRelaySync(t.Context(), missing)
		if time.Since(started) != 0 {
			t.Fatal("endpoint cancellation did not interrupt handoff")
		}
	})
}

func TestRelayStatusTracksPublishedCircuits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ep := &libp2pEndpoint{ctx: ctx, reservationsReady: make(chan struct{})}
		for _, addr := range []string{fixtureRelayTCP, fixtureRelayQUIC} {
			spec, err := parseLibp2pRelay(addr)
			if err != nil {
				t.Fatal(err)
			}
			ep.activeRelays = append(ep.activeRelays, &libp2pRelay{spec: spec, leg: &livenessPath{}, notify: ep.notifyReservationsLocked})
		}
		host := &Link{endpoint: ep}
		events := make(chan RelayStatus, 8)
		go host.WatchRelayStatus(ctx, func(status RelayStatus) { events <- status })
		check := func(want int) {
			t.Helper()
			synctest.Wait()
			if len(events) != 1 {
				t.Fatalf("expected one change, got %d", len(events))
			}
			status := <-events
			if status.Registered != want || !slices.Equal(status.Relays, []string{fixtureRelayTCP, fixtureRelayQUIC}) || len(liveLibp2pRelays(ep.activeRelays)) != want {
				t.Fatalf("want %d registered circuits, got %+v", want, status)
			}
		}
		check(0) // The configured, connected legs are not yet reservations.
		confirm := func(r *libp2pRelay, lifetime time.Duration) {
			ep.mu.Lock()
			r.verified, r.expires = time.Now(), time.Now().Add(lifetime)
			ep.notifyReservationsLocked()
			ep.mu.Unlock()
		}
		first, second := ep.activeRelays[0], ep.activeRelays[1]
		confirm(first, time.Hour)
		check(1)
		confirm(second, time.Second)
		check(2)
		time.Sleep(time.Second)
		check(1)
		ep.mu.Lock()
		first.refresh()
		ep.mu.Unlock()
		check(0)
		confirm(first, time.Hour)
		check(1)
		time.Sleep(relayConfirmationInterval + ioTimeout)
		check(0)
		cancel()
		synctest.Wait()
		confirm(first, time.Hour)
		synctest.Wait()
		if len(events) != 0 {
			t.Fatal("observer outlived its owner")
		}
	})
}

func TestRelayCandidateTimeoutRetiresOnlyItsVerifiedLeg(t *testing.T) {
	activeLeg, stalled := &livenessPath{}, &livenessPath{}
	active := &libp2pRelay{leg: activeLeg, expires: time.Now().Add(time.Hour), verified: time.Now()}
	candidate := &libp2pRelay{}
	ep := &libp2pEndpoint{
		activeRelays: []*libp2pRelay{active},
		reservations: map[*libp2pRelay]struct{}{active: {}, candidate: {}},
	}
	ep.expireRelayLeg(t.Context(), candidate, nil, stalled)
	if !stalled.closed || !active.live(time.Now()) {
		t.Fatal("retry must not reuse the candidate's stalled leg or disturb the active relay")
	}
	delete(ep.reservations, candidate)
	replacement := &livenessPath{}
	ep.expireRelayLeg(t.Context(), candidate, nil, replacement)
	if replacement.closed {
		t.Fatal("a retired candidate closed a replacement connection")
	}
}

func TestRelayReconfirmsLongLeaseWithoutRouteNotification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		id := libp2pTestIdentity(37).ID()
		key, err := lpcrypto.UnmarshalEd25519PublicKey(id[:])
		if err != nil {
			t.Fatal(err)
		}
		remote, err := peer.IDFromPublicKey(key)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := parseLibp2pRelay("/ip4/127.0.0.1/tcp/4001/p2p/" + remote.String())
		if err != nil {
			t.Fatal(err)
		}
		host := &renewalHost{stallRenewal: true}
		ep := &libp2pEndpoint{ctx: ctx, host: host, reservations: make(map[*libp2pRelay]struct{}), reservationsReady: make(chan struct{})}
		leg := &renewalLeg{ep: ep, livenessPath: livenessPath{addr: spec.info.Addrs[0], peer: remote, key: key}}
		left, right := libp2pPipePair(t)
		host.next = &renewalStream{left, leg}
		ep.mu.Lock()
		r := ep.startRelayLocked(spec)
		ep.activeRelays = []*libp2pRelay{r}
		ep.mu.Unlock()
		defer ep.retireRelays([]*libp2pRelay{r}, false)
		reader := util.NewDelimitedReader(right, 4096)
		defer reader.Close()
		var request pb.HopMessage
		if err := reader.ReadMsg(&request); err != nil || request.GetType() != pb.HopMessage_RESERVE {
			t.Fatalf("expected a reservation request: %v", err)
		}
		expires := uint64(time.Now().Add(time.Hour).Unix())
		reply := &pb.HopMessage{Type: pb.HopMessage_STATUS.Enum(), Status: pb.Status_OK.Enum(), Reservation: &pb.Reservation{Expire: &expires}}
		if err := util.NewDelimitedWriter(right).WriteMsg(reply); err != nil {
			t.Fatal(err)
		}
		live := func() bool {
			synctest.Wait()
			ep.mu.Lock()
			defer ep.mu.Unlock()
			return r.live(time.Now())
		}
		if !live() {
			t.Fatal("first reserve did not publish the circuit")
		}
		// The NAT mapping disappears silently, leaving TCP apparently open.
		time.Sleep(relayConfirmationInterval)
		if !live() {
			t.Fatal("lease lost before renewal timeout")
		}
		time.Sleep(ioTimeout)
		synctest.Wait()
		cancel()
		ep.relayWork.Wait()
		if len(host.attempts) != 2 || host.attempts[1].Sub(host.attempts[0]) != relayConfirmationInterval {
			t.Fatalf("expected a renewal before half the hour-long lease, attempts %v", host.attempts)
		}
		if !leg.closed || r.live(time.Now()) {
			t.Fatal("silent leg still advertised after renewal timeout")
		}
	})
}
