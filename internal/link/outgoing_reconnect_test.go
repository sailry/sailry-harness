//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

type reconnectEndpoint struct {
	fixturePairEndpoint
	attempts int
	first    peertransport.Connection
}

func (ep *reconnectEndpoint) Connect(ctx context.Context, _ EndpointAddress, _ string) (peertransport.Connection, error) {
	ep.attempts++
	if ep.connection != nil {
		return ep.connection, nil
	}
	if ep.attempts == 1 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
			if ep.first != nil {
				return ep.first, nil
			}
			return nil, context.DeadlineExceeded
		}
	}
	return nil, errors.New("transport error")
}

type reconnectConnection struct{ fixtureConnection }

func (*reconnectConnection) WaitPath(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestPeerReconnectReportsAgainAfterRecovery(t *testing.T) {
	buf := captureLinkReports(t)
	link := newFixtureLink(t)
	ep := &reconnectEndpoint{attempts: 1}
	link.endpoint = ep
	address := EndpointAddress{ID: protocol.NodeID{2}, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4001"}`)}}
	if err := link.SetTrust(t.Context(), address.ID, true); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_, _ = link.Inspect(t.Context(), address)
	}
	version, hasNode := uint16(protocol.VERSION), true
	ep.connection = &reconnectConnection{fixtureConnection{
		info: peertransport.ConnectionInfo{RemoteID: address.ID, ALPN: wire.NodeALPN},
		stream: newFixtureStream(fixtureFrames(t, wire.Reply{Kind: wire.ReplyEndpoint,
			Endpoint: &wire.Endpoint{Protocol: &version, HasNode: &hasNode, Execution: true}})),
	}}
	if err := link.UpdatePeer(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	link.Disconnect(address.ID)
	ep.connection = nil
	_, _ = link.Inspect(t.Context(), address)
	if strings.Count(buf.String(), "peer_reconnect") != 2 {
		t.Fatalf("expected one report per outage: %s", buf.String())
	}
}

func TestFirstDialWaitsForPairingAcknowledgement(t *testing.T) {
	for _, scenario := range []string{"confirmed", "canceled", "revoked", "closed"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reports := captureLinkReports(t)
				link := newFixtureLink(t)
				ep := &reconnectEndpoint{}
				link.endpoint = ep
				peer := EndpointAddress{ID: protocol.NodeID{2}, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4001"}`)}}
				offer := &pairingOffer{role: PairingExecutor, deadline: link.now().Add(invitationLifetime), stop: make(chan struct{}), paired: make(chan struct{})}
				link.offer = offer
				hasNode := true
				if _, _, err := link.acceptPairingIdentity(t.Context(), offer.token, peer.ID, peer, &hasNode, offer.role); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan error, 1)
				go func() { _, err := link.Inspect(ctx, peer); done <- err }()
				synctest.Wait()
				if ep.attempts != 0 {
					t.Fatal("observer dialed before the claimant saved the pairing")
				}
				switch scenario {
				case "confirmed":
					link.confirmPairing(offer)
				case "canceled":
					cancel()
				case "revoked":
					if err := link.SetTrust(ctx, peer.ID, false); err != nil {
						t.Fatal(err)
					}
				case "closed":
					offer.cancel()
				}
				// The fixture transport fails its first dial. Only confirmation
				// should have let this observer reach that transport.
				err := <-done
				want := 0
				if scenario == "confirmed" {
					want = 1
				}
				if err == nil || ep.attempts != want || strings.Count(reports.String(), "peer_reconnect") != want {
					t.Fatalf("inspect: %v, attempts = %d, want %d, reports: %s", err, ep.attempts, want, reports.String())
				}
			})
		})
	}
}

func TestConcurrentPeerReconnect(t *testing.T) {
	for _, scenario := range []string{"same", "inspect-failed", "identity-mismatch", "changed-address", "canceled-owner", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				buf := captureLinkReports(t)
				link := newFixtureLink(t)
				ep := &reconnectEndpoint{}
				link.endpoint = ep
				address := EndpointAddress{ID: protocol.NodeID{2}, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4001"}`)}}
				if err := link.SetTrust(t.Context(), address.ID, true); err != nil {
					t.Fatal(err)
				}
				if scenario == "inspect-failed" || scenario == "identity-mismatch" {
					conn := &fixtureConnection{info: peertransport.ConnectionInfo{RemoteID: address.ID, ALPN: wire.NodeALPN}, openErr: peertransport.ErrClosed}
					if scenario == "identity-mismatch" {
						conn.info.RemoteID = protocol.NodeID{3}
					}
					ep.first = conn
				}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				go func() { _ = link.Remote(address).WatchConnection(ctx, func(ConnectionInfo) {}) }()
				synctest.Wait()
				next := address
				if scenario == "changed-address" {
					next.Addrs = []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4002"}`)}
				}
				done := make(chan error, 1)
				go func() { _, err := link.Inspect(t.Context(), next); done <- err }()
				synctest.Wait()
				if scenario == "canceled-owner" {
					stop()
				}
				if scenario == "revoked" {
					if err := link.SetTrust(t.Context(), address.ID, false); err != nil {
						t.Fatal(err)
					}
				}
				err := <-done
				stop()
				synctest.Wait()
				if scenario == "revoked" {
					if err == nil || ep.attempts != 1 {
						t.Fatalf("revoked waiter reconnected: %v, attempts = %d", err, ep.attempts)
					}
					return
				}
				if err == nil || faultValue(err).Code != protocol.ErrorCodeUnavailable {
					t.Fatalf("inspect returned %v", err)
				}
				if scenario == "same" || scenario == "inspect-failed" {
					want := `"reason":"timeout"`
					if scenario == "inspect-failed" {
						want = `"stage":"inspect"`
					}
					if ep.attempts != 1 || strings.Count(buf.String(), "peer_reconnect") != 1 || !strings.Contains(buf.String(), want) {
						t.Fatalf("overlapping dial attempts = %d, reports: %s", ep.attempts, buf.String())
					}
					// A new request after the failed attempt must be free to retry.
					_, _ = link.Inspect(t.Context(), address)
				}
				if ep.attempts != 2 {
					t.Fatalf("independent attempt suppressed: %d", ep.attempts)
				}
			})
		})
	}
}
