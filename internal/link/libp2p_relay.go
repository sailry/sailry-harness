//go:build !sailry_no_remote

package link

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	lpprotocol "github.com/libp2p/go-libp2p/core/protocol"
	relayclient "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
)

const libp2pRelayProtection = "sailry-link-relay"

// A half-open TCP connection can outlive a changed NAT mapping without a
// disconnect event. Bound how long we rely on it even for hour-long leases.
const relayConfirmationInterval = time.Minute

type libp2pRelay struct {
	spec   libp2pRelaySpec
	cancel context.CancelFunc
	done   chan struct{}
	wake   chan struct{}
	notify func()

	leg      network.Conn
	expires  time.Time
	verified time.Time
}

// Called with endpoint.mu held. A TCP socket can appear open long after
// the route changed. Keep the leg for renewal, but stop advertising it.
func (relay *libp2pRelay) refresh() {
	if !relay.expires.IsZero() {
		relay.expires = time.Time{}
		if relay.notify != nil {
			relay.notify()
		}
	}
	select {
	case relay.wake <- struct{}{}:
	default:
	}
}

func (endpoint *libp2pEndpoint) notifyReservationsLocked() {
	close(endpoint.reservationsReady)
	endpoint.reservationsReady = make(chan struct{})
}

func (relay *libp2pRelay) liveUntil() time.Time {
	deadline := relay.verified.Add(relayConfirmationInterval + ioTimeout)
	if relay.expires.Before(deadline) {
		return relay.expires
	}
	return deadline
}

func (relay *libp2pRelay) live(now time.Time) bool {
	return relay.leg != nil && !relay.leg.IsClosed() && !now.Before(relay.verified) && now.Before(relay.liveUntil())
}

func liveLibp2pRelays(relays []*libp2pRelay) []ma.Multiaddr {
	now := time.Now()
	var ready []ma.Multiaddr
	for _, relay := range relays {
		if relay.live(now) {
			ready = append(ready, relay.spec.circuit)
		}
	}
	return ready
}

func (endpoint *libp2pEndpoint) watchRelayStatus(ctx context.Context, report func(RelayStatus)) {
	previous := RelayStatus{Registered: -1}
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for ctx.Err() == nil && endpoint.ctx.Err() == nil {
		var status RelayStatus
		var expiry time.Time
		endpoint.mu.Lock()
		changed, now := endpoint.reservationsReady, time.Now()
		for _, relay := range endpoint.activeRelays {
			circuit := relay.spec.circuit
			status.Relays = append(status.Relays, circuit[:len(circuit)-1].String())
			if relay.live(now) {
				status.Registered++
				if until := relay.liveUntil(); expiry.IsZero() || until.Before(expiry) {
					expiry = until
				}
			}
		}
		endpoint.mu.Unlock()
		if status.Registered != previous.Registered || !slices.Equal(status.Relays, previous.Relays) {
			previous = status
			report(status)
		}
		// A short lease can expire while its renewal stream is still pending.
		var expired <-chan time.Time
		if !expiry.IsZero() {
			if timer == nil {
				timer = time.NewTimer(time.Until(expiry))
			} else {
				timer.Reset(time.Until(expiry))
			}
			expired = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-endpoint.ctx.Done():
			return
		case <-changed:
		case <-expired:
		}
	}
}

func (endpoint *libp2pEndpoint) readyRelays(ctx context.Context) ([]ma.Multiaddr, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if endpoint.ctx.Err() != nil {
			return nil, peertransport.ErrClosed
		}
		endpoint.mu.Lock()
		// Online gates new invitations. Coalesce callers and reuse a recent
		// confirmation, but never rely on a long-lived lease alone.
		now := time.Now()
		for _, relay := range endpoint.activeRelays {
			if !relay.expires.IsZero() && (!relay.live(now) || now.Sub(relay.verified) >= ioTimeout) {
				relay.refresh()
			}
		}
		ready, direct, changed := liveLibp2pRelays(endpoint.activeRelays), len(endpoint.activeRelays) == 0, endpoint.reservationsReady
		endpoint.mu.Unlock()
		if direct || len(ready) > 0 {
			return ready, nil
		}
		select {
		case <-ctx.Done():
		case <-endpoint.ctx.Done():
		case <-changed:
		}
	}
}

func (endpoint *libp2pEndpoint) SetRelays(ctx context.Context, values []string) error {
	specs, err := parseLibp2pRelays(values)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-endpoint.ctx.Done():
		return peertransport.ErrClosed
	case endpoint.relayUpdate <- struct{}{}:
	}
	defer func() { <-endpoint.relayUpdate }()

	endpoint.mu.Lock()
	if err := ctx.Err(); err != nil {
		endpoint.mu.Unlock()
		return err
	}
	if endpoint.ctx.Err() != nil {
		endpoint.mu.Unlock()
		return peertransport.ErrClosed
	}
	previous := endpoint.activeRelays
	for _, spec := range specs {
		if spec.info.ID == endpoint.host.ID() {
			endpoint.mu.Unlock()
			return invalidLink("a libp2p endpoint cannot use itself as a relay")
		}
		for _, relay := range previous {
			if relay.spec.info.ID == spec.info.ID && !relay.spec.circuit.Equal(spec.circuit) {
				endpoint.mu.Unlock()
				return invalidLink("remove the existing relay before changing the address for its peer ID")
			}
		}
	}
	endpoint.storeRelayRulesLocked(previous, specs)
	var next, added []*libp2pRelay
	for _, spec := range specs {
		i := slices.IndexFunc(previous, func(r *libp2pRelay) bool { return r.spec.info.ID == spec.info.ID })
		if i >= 0 {
			previous[i].refresh()
			next = append(next, previous[i])
		} else {
			relay := endpoint.startRelayLocked(spec)
			next, added = append(next, relay), append(added, relay)
		}
	}
	endpoint.mu.Unlock()

	for {
		endpoint.mu.Lock()
		err := ctx.Err()
		if endpoint.ctx.Err() != nil {
			err = peertransport.ErrClosed
		}
		if err != nil {
			endpoint.storeRelayRulesLocked(previous, nil)
			endpoint.mu.Unlock()
			endpoint.retireRelays(added, false)
			return err
		}
		if len(next) == 0 || len(liveLibp2pRelays(next)) > 0 {
			var removed []*libp2pRelay
			for _, relay := range previous {
				if !slices.Contains(next, relay) {
					removed = append(removed, relay)
				}
			}
			// Notify over the old circuit before removing its only leg. Snapshot
			// the next notification under the publication lock: an in-flight
			// inspection of the previous selection cannot satisfy this barrier.
			var notices []<-chan struct{}
			if len(removed) != 0 && len(next) != 0 {
				for _, conn := range endpoint.incomingNodes {
					if conn.relayNotice != nil && conn.route == "relay" {
						notices = append(notices, conn.relayNotice)
					}
				}
			}
			endpoint.activeRelays = next
			endpoint.storeRelayRulesLocked(next, nil)
			endpoint.notifyReservationsLocked()
			endpoint.mu.Unlock()
			endpoint.waitRelaySync(ctx, notices...)
			endpoint.retireRelays(removed, true)
			return nil
		}
		changed := endpoint.reservationsReady
		endpoint.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-endpoint.ctx.Done():
		case <-changed:
		}
	}
}

func (endpoint *libp2pEndpoint) storeRelayRulesLocked(active []*libp2pRelay, candidates []libp2pRelaySpec) {
	rules := &libp2pRelayRules{}
	for _, relay := range active {
		rules.active = append(rules.active, relay.spec)
	}
	rules.reserving = slices.Clone(rules.active)
	for _, spec := range candidates {
		if !rules.reservationPeer(spec.info.ID) {
			rules.reserving = append(rules.reserving, spec)
		}
	}
	endpoint.gater.rules.Store(rules)
}

func (endpoint *libp2pEndpoint) startRelayLocked(spec libp2pRelaySpec) *libp2pRelay {
	ctx, cancel := context.WithCancel(endpoint.ctx)
	relay := &libp2pRelay{spec: spec, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1), notify: endpoint.notifyReservationsLocked}
	endpoint.reservations[relay] = struct{}{}
	endpoint.relayWork.Add(1)
	go endpoint.maintainRelay(ctx, relay)
	return relay
}

func (endpoint *libp2pEndpoint) retireRelays(relays []*libp2pRelay, disconnect bool) {
	for _, relay := range relays {
		relay.cancel()
	}
	for _, relay := range relays {
		<-relay.done
		endpoint.mu.Lock()
		delete(endpoint.reservations, relay)
		endpoint.mu.Unlock()
		if disconnect && endpoint.ctx.Err() == nil {
			_ = endpoint.host.Network().ClosePeer(relay.spec.info.ID)
		}
	}
}

func (endpoint *libp2pEndpoint) maintainRelay(ctx context.Context, relay *libp2pRelay) {
	defer endpoint.relayWork.Done()
	defer close(relay.done)
	id := relay.spec.info.ID
	endpoint.host.ConnManager().Protect(id, libp2pRelayProtection)
	defer endpoint.host.ConnManager().Unprotect(id, libp2pRelayProtection)
	var outage linkOutage
	var delay time.Duration
	backoff := time.Second
	for ctx.Err() == nil {
		if delay != 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-relay.wake:
				timer.Stop()
			case <-timer.C:
			}
		}
		started := time.Now()
		leg, expiry, stage, err := endpoint.reserveRelay(ctx, relay)
		if ctx.Err() != nil {
			return
		}
		endpoint.mu.Lock()
		if leg != nil {
			relay.leg = leg
		}
		// This worker is the sole receiver. A refresh queued during Reserve
		// invalidates even a successful reply from the previous route.
		if len(relay.wake) != 0 {
			endpoint.mu.Unlock()
			delay = 0
			continue
		}
		// The monotonic clock may pause while a laptop sleeps. Compare the
		// last confirmation by wall time, just like the relay's expiry.
		relay.expires, relay.verified = expiry, time.Now().Round(0)
		// A disconnect can reach pathChanged before the new leg is stored.
		// In that case no wake is pending: retry instead of sleeping until renewal.
		live := err == nil && relay.live(time.Now())
		endpoint.notifyReservationsLocked()
		endpoint.mu.Unlock()
		if live {
			outage = linkOutage{}
			delay = min(relayConfirmationInterval, max(time.Second, time.Until(expiry)/2))
			backoff = time.Second
		} else {
			reason := linkFailureReason(err)
			if err == nil {
				reason = "closed"
			}
			outage.failed(ctx, "relay_reservation", stage, reason, started)
			delay = backoff
			backoff = min(15*time.Second, 2*backoff)
		}
	}
}

// Reserve sets its own I/O deadline once it opens a stream. Reset that stream
// on cancellation so selection deadlines and endpoint teardown also bound I/O.
type libp2pReservationHost struct {
	host.Host
	spec libp2pRelaySpec
	leg  network.Conn
	stop func()
}

func (h *libp2pReservationHost) NewStream(ctx context.Context, id peer.ID, protocols ...lpprotocol.ID) (network.Stream, error) {
	raw, err := h.Host.NewStream(network.WithNoDial(ctx, "static relay reservation"), id, protocols...)
	if err != nil {
		return nil, err
	}
	leg := raw.Conn()
	key := leg.RemotePublicKey()
	if key == nil || !id.MatchesPublicKey(key) || !h.spec.matchesLeg(leg.RemotePeer(), leg.RemoteMultiaddr()) {
		_ = raw.Reset()
		return nil, errors.New("libp2p relay connection does not match its configured path")
	}
	h.leg = leg
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = raw.Reset()
		close(interrupted)
	})
	h.stop = func() {
		if !stop() {
			<-interrupted
		}
	}
	return raw, nil
}

// A half-open leg may stall Connect or NewStream before Reserve can report
// its stream. Retire only the verified leg this worker was renewing. Closing
// the entire peer could interrupt a concurrent replacement or another path.
func (endpoint *libp2pEndpoint) expireRelayLeg(ctx context.Context, relay *libp2pRelay, previous, opened network.Conn) {
	endpoint.mu.Lock()
	if opened == nil && relay.leg == previous {
		opened = previous
	}
	// A SetRelays candidate also owns its verified connection. Reusing a
	// stalled one on every retry can exhaust the selection deadline before
	// this relay has ever made it into activeRelays.
	_, reserving := endpoint.reservations[relay]
	if opened == nil || ctx.Err() != nil || (!reserving && !slices.Contains(endpoint.activeRelays, relay)) {
		endpoint.mu.Unlock()
		return
	}
	if relay.leg == opened {
		// Detach first so pathChanged cannot bypass the worker's backoff.
		relay.leg = nil
		relay.expires = time.Time{}
		endpoint.notifyReservationsLocked()
	}
	endpoint.mu.Unlock()
	_ = opened.Close()
}

func (endpoint *libp2pEndpoint) reserveRelay(ctx context.Context, relay *libp2pRelay) (network.Conn, time.Time, string, error) {
	endpoint.mu.Lock()
	previous := relay.leg
	// One attempt covers all refresh requests received before it starts.
	select {
	case <-relay.wake:
	default:
	}
	endpoint.mu.Unlock()
	endpoint.clearDialBackoff(relay.spec.info.ID)
	scoped, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	if err := endpoint.host.Connect(scoped, relay.spec.info); err != nil {
		if scoped.Err() != nil {
			endpoint.expireRelayLeg(ctx, relay, previous, nil)
			return nil, time.Time{}, "dial", scoped.Err()
		}
		return nil, time.Time{}, "dial", err
	}
	h := &libp2pReservationHost{Host: endpoint.host, spec: relay.spec}
	reservation, err := relayclient.Reserve(scoped, h, relay.spec.info)
	if h.stop != nil {
		h.stop()
	}
	stage := "reserve"
	if h.leg == nil {
		stage = "open_stream"
	}
	if scoped.Err() != nil {
		endpoint.expireRelayLeg(ctx, relay, previous, h.leg)
		return nil, time.Time{}, stage, scoped.Err()
	}
	if err != nil {
		return nil, time.Time{}, stage, err
	}
	if voucher := reservation.Voucher; voucher != nil && (voucher.Relay != relay.spec.info.ID || voucher.Peer != h.ID() || !voucher.Expiration.Equal(reservation.Expiration)) {
		return nil, time.Time{}, "voucher", errors.New("libp2p relay reservation voucher does not match the reservation")
	}
	return h.leg, reservation.Expiration, "reserve", nil
}
