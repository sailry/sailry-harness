//go:build !sailry_no_remote

package link

import (
	"context"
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
	attempts []time.Time
}

func (h *renewalHost) Connect(context.Context, peer.AddrInfo) error {
	h.attempts = append(h.attempts, time.Now())
	return nil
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

func TestRelayRenewalTimeoutKeepsBackoff(t *testing.T) {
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
		left, _ := libp2pPipePair(t) // The relay never answers the renewal.
		host := &renewalHost{}
		host.next = &renewalStream{left, leg}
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
