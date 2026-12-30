//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	ma "github.com/multiformats/go-multiaddr"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

// Syntactic fixtures only; none of these addresses are dialed.
func testRelayCircuit(relay, base string) string {
	return strings.Replace(relay, "/ip4/127.0.0.1", base, 1) + "/p2p-circuit"
}

func TestRelayHintsRefreshDuringInspectAndNetworkChange(t *testing.T) {
	ctx, link := t.Context(), newFixtureLink(t)
	link.selection = &protocol.NetworkSelection{Kind: "direct"}
	link.nodeID = libp2pTestIdentity(18).ID()
	id := libp2pTestIdentity(19).ID()
	direct := encodeLibp2pAddress(id, nil, []ma.Multiaddr{ma.StringCast("/ip4/192.168.1.11/tcp/4001")})
	if err := link.pairPeer(ctx, id, DirectionHost); err != nil {
		t.Fatal(err)
	}
	if err := link.remember(ctx, direct); err != nil {
		t.Fatal(err)
	}
	version, hasNode := uint16(protocol.VERSION), true
	answer := func(hint string) contextStream {
		return newFixtureStream(fixtureFrames(t, wire.Reply{Kind: wire.ReplyEndpoint, Endpoint: &wire.Endpoint{
			Protocol: &version, HasNode: &hasNode, Execution: true, RelayHints: []string{hint},
		}}))
	}
	a := testRelayCircuit(fixtureRelayTCP, "/ip4/8.8.8.8")
	b := testRelayCircuit(fixtureRelayQUIC, "/ip4/1.1.1.1")
	c := testRelayCircuit(fixtureRelayTCP, "/ip4/8.8.4.4")
	conn := &reconnectConnection{fixtureConnection{info: peertransport.ConnectionInfo{RemoteID: id, ALPN: wire.NodeALPN}, stream: answer(a)}}
	link.endpoint = &fixturePairEndpoint{connection: conn}
	defer link.Disconnect(id)
	check := func(hint string) {
		t.Helper()
		want := encodeLibp2pAddress(id, []ma.Multiaddr{ma.StringCast(hint)}, nil)
		got := link.currentAddress(direct)
		if !addressIncludes(got, want) || !addressIncludes(got, direct) || len(got.Addrs) != 2 {
			t.Fatal("inspection did not replace the current circuit")
		}
	}
	if _, _, err := link.connection(ctx, direct, true); err != nil {
		t.Fatal(err)
	}
	check(a)
	conn.stream = answer(b)
	if _, err := link.Inspect(ctx, direct); err != nil {
		t.Fatal(err)
	}
	check(b)
	conn.stream = answer(c)
	link.endpoint = fixtureRebindingEndpoint{}
	if err := link.NetworkChanged(ctx); err != nil {
		t.Fatal(err)
	}
	check(c)
}

type relayHintFixtureStore struct {
	*membershipFixtureStore
	relations []PeerRelationship
}

func (store *relayHintFixtureStore) Relationships(context.Context) ([]PeerRelationship, error) {
	return slices.Clone(store.relations), nil
}

func TestRelayHintsRequireActiveDirectMembership(t *testing.T) {
	ctx, link := t.Context(), newFixtureLink(t)
	link.selection = &protocol.NetworkSelection{Kind: "direct"}
	link.nodeID = libp2pTestIdentity(27).ID()
	id := libp2pTestIdentity(28).ID()
	direct := encodeLibp2pAddress(id, nil, []ma.Multiaddr{ma.StringCast("/ip4/192.168.2.15/tcp/4001")})
	if err := link.pairPeer(ctx, id, DirectionHost); err != nil {
		t.Fatal(err)
	}
	if err := link.remember(ctx, direct); err != nil {
		t.Fatal(err)
	}
	store := &relayHintFixtureStore{
		membershipFixtureStore: &membershipFixtureStore{fixturePeerStore: link.store.(*fixturePeerStore)},
		relations:              []PeerRelationship{{ID: id}},
	}
	link.store = store
	version, hasNode := uint16(protocol.VERSION), true
	hint := testRelayCircuit(fixtureRelayTCP, "/ip4/8.8.8.8")
	reply := wire.Reply{Kind: wire.ReplyEndpoint, Endpoint: &wire.Endpoint{
		Protocol: &version, HasNode: &hasNode, Execution: true, RelayHints: []string{hint},
	}}
	unchanged := func(ctx context.Context) {
		t.Helper()
		link.learnRelayHints(ctx, id, reply)
		if got := link.currentAddress(EndpointAddress{ID: id}); len(got.Addrs) != 1 || !addressIncludes(got, direct) {
			t.Fatal("unverified inspection modified the paired address")
		}
	}
	link.peerKinds.Store(id, true)
	unchanged(ctx) // Directory only
	store.relations[0].Direct = true
	store.relations[0].DirectDirection = DirectionController
	unchanged(ctx)
	store.relations[0].DirectDirection = DirectionHost
	store.relations[0].Removed = true
	unchanged(ctx)
	store.relations[0].Removed = false
	link.peerKinds.Delete(id)
	unchanged(ctx)
	link.peerKinds.Store(id, true)
	version++
	unchanged(ctx)
	version--
	hasNode = false
	unchanged(ctx)
	hasNode = true
	reply.Kind = wire.ReplyRejected
	unchanged(ctx)
	reply.Kind = wire.ReplyEndpoint
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	unchanged(canceled)
	link.learnRelayHints(ctx, id, reply)
	learned := link.currentAddress(EndpointAddress{ID: id})
	if len(learned.Addrs) != 2 || !addressIncludes(learned, direct) || !slices.ContainsFunc(learned.Addrs, isCircuitHint) {
		t.Fatal("direct host did not publish a new relay")
	}
	changed := link.peersChanged()
	link.learnRelayHints(ctx, id, reply)
	link.learnRelayHints(ctx, id, wire.Reply{Kind: wire.ReplyEndpoint, Endpoint: &wire.Endpoint{}})
	select {
	case <-changed:
		t.Fatal("a duplicate or legacy inspection rewrote addresses")
	default:
	}
	if err := link.SetTrust(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	link.learnRelayHints(ctx, id, reply)
	if peers, err := link.Peers(ctx); err != nil || len(peers) != 0 {
		t.Fatal("late relay hints restored a revoked pairing")
	}
}

func TestRelayHintsValidateEntireSetAndPreserveApprovedDNS(t *testing.T) {
	link := newFixtureLink(t)
	link.selection = &protocol.NetworkSelection{Kind: "direct"}
	link.nodeID = libp2pTestIdentity(61).ID()
	id := libp2pTestIdentity(62).ID()
	dns := testRelayCircuit(fixtureRelayTCP, "/dns4/approved.example")
	old := encodeLibp2pAddress(id, []ma.Multiaddr{ma.StringCast(dns)}, []ma.Multiaddr{ma.StringCast("/ip4/192.168.1.11/tcp/4230")})
	old.Addrs = append(old.Addrs, json.RawMessage(`{"Future":"retained"}`))
	a := testRelayCircuit(fixtureRelayTCP, "/ip4/8.8.8.8")
	b := testRelayCircuit(fixtureRelayQUIC, "/ip6/2606:4700:4700::1111")
	for _, base := range []string{"/ip4/127.0.0.1", "/ip4/10.0.0.1", "/ip4/169.254.169.254", "/ip4/0.0.0.0", "/ip4/100.64.1.1", "/ip6/::1", "/ip6/fe80::1", "/ip6/fd00::1", "/ip6/64:ff9b::7f00:1", "/dns4/attacker.example", "/dns6/2606:4700:4700::1111"} {
		if got := link.refreshedRelayAddress(old, []string{testRelayCircuit(fixtureRelayTCP, base), b}); !addressIncludes(old, got) || !addressIncludes(got, old) {
			t.Fatalf("accepted untrusted redirect: %s", base)
		}
	}
	for _, target := range []protocol.NodeID{link.nodeID, id} {
		info, _ := libp2pAddressInfo(EndpointAddress{ID: target})
		bad := fmt.Sprintf("/ip4/8.8.8.8/tcp/4001/p2p/%s/p2p-circuit", info.ID)
		if got := link.refreshedRelayAddress(old, []string{bad}); !addressIncludes(got, old) {
			t.Fatal("accepted a self-referential circuit")
		}
	}
	for _, bad := range [][]string{{}, {b, b}, {b, a, a}, {b, "invalid"}, {b, "/ip4/8.8.8.8/tcp/80"}, {b + "/p2p-circuit"}, {b + strings.Repeat("x", libp2pMaxHintBytes)}} {
		if got := link.refreshedRelayAddress(old, bad); !addressIncludes(old, got) || !addressIncludes(got, old) {
			t.Fatal("partially applied invalid relay hints")
		}
	}
	updated := link.refreshedRelayAddress(old, []string{a, b})
	if len(updated.Addrs) != 4 || !addressIncludes(updated, old) {
		t.Fatal("approved DNS, future field, or listener lost")
	}
	link.addresses[id] = old
	candidate, err := CandidateAddress(old, fixtureRelaySelection(fixtureRelayQUIC))
	if err != nil || !addressIncludes(link.currentAddress(candidate), candidate) {
		t.Fatal("discarded explicit fallback candidate")
	}
}

func TestRelayHintsAdvertiseOnlyToDirectControllers(t *testing.T) {
	ctx, link := t.Context(), newFixtureLink(t)
	link.handler = fixtureHandler{}
	id := libp2pTestIdentity(37).ID()
	spec, err := parseLibp2pRelay(strings.Replace(fixtureRelayTCP, "/ip4/127.0.0.1", "/dns4/selected.example", 1))
	if err != nil {
		t.Fatal(err)
	}
	leg := &livenessPath{addr: ma.StringCast("/ip4/8.8.8.8/tcp/4001")}
	relay := &libp2pRelay{spec: spec, leg: leg, verified: time.Now(), expires: time.Now().Add(time.Hour)}
	link.endpoint = &libp2pEndpoint{activeRelays: []*libp2pRelay{relay}}
	check := func(hasNode bool, want ...string) {
		t.Helper()
		var reply wire.Endpoint
		link.inspectRelayHints(ctx, id, hasNode, &reply)
		if !slices.Equal(reply.RelayHints, want) {
			t.Fatalf("advertised relay hints: %v, want %v", reply.RelayHints, want)
		}
	}
	check(false)
	if err := link.pairPeer(ctx, id, DirectionHost); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := link.SetDirection(ctx, id, DirectionController); err != nil {
		t.Fatal(err)
	}
	check(true)
	check(false, testRelayCircuit(fixtureRelayTCP, "/ip4/8.8.8.8"))
	leg.closed = true
	check(false)
	leg.closed = false
	leg.addr = ma.StringCast("/ip4/10.0.0.1/tcp/4001")
	check(false)
	leg.addr = ma.StringCast("/ip4/8.8.8.8/tcp/4001")
	relay.expires = time.Time{}
	check(false)
}
