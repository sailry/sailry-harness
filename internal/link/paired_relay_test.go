//go:build !sailry_no_remote

package link

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPairedRelayCandidatesAreDialOnly(t *testing.T) {
	ctx, link := t.Context(), newFixtureLink(t)
	direct := EndpointAddress{ID: protocol.NodeID{42}, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4003"}`)}}
	custom := fixtureRelaySelection(fixtureRelayTCP)
	link.selection = &custom
	// No certified peer identity: the candidate must never reach peer storage.
	endpoint := &fixturePairEndpoint{connection: &fixtureConnection{}}
	link.endpoint = endpoint
	if _, err := link.Inspect(ctx, direct); faultValue(err).Code != protocol.ErrorCodePermissionDenied || len(endpoint.dialed.Addrs) != 0 {
		t.Fatalf("unpaired dial = %v, %v", endpoint.dialed, err)
	}
	if err := link.SetTrust(ctx, direct.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := link.remember(ctx, direct); err != nil {
		t.Fatal(err)
	}
	if _, err := link.Inspect(ctx, EndpointAddress{ID: direct.ID}); faultValue(err).Code != protocol.ErrorCodePermissionDenied {
		t.Fatalf("unverified peer was not rejected: %v", err)
	}
	want, err := CandidateAddress(direct, custom)
	if err != nil || len(endpoint.dialed.Addrs) != 2 || !addressIncludes(endpoint.dialed, want) {
		t.Fatalf("dial did not include both routes: %v, %v", endpoint.dialed, err)
	}
	peers, err := link.Peers(ctx)
	if err != nil || len(peers) != 1 || len(peers[0].Addrs) != 1 || !addressIncludes(peers[0], direct) {
		t.Fatalf("failed authentication changed remembered routes: %v, %v", peers, err)
	}
	link.selection = &protocol.NetworkSelection{Kind: "direct"}
	if _, err := link.Inspect(ctx, EndpointAddress{ID: direct.ID}); faultValue(err).Code != protocol.ErrorCodePermissionDenied ||
		len(endpoint.dialed.Addrs) != 1 || !addressIncludes(endpoint.dialed, direct) {
		t.Fatalf("previous network leaked into a direct dial: %v, %v", endpoint.dialed, err)
	}
}

func TestPairedDialKeepsConfiguredRelaysAtHintLimit(t *testing.T) {
	link := newFixtureLink(t)
	link.selection = &protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{fixtureRelayTCP, fixtureRelayQUIC}}}
	address := EndpointAddress{ID: protocol.NodeID{42}}
	for i := range libp2pMaxHints {
		address.Addrs = append(address.Addrs, json.RawMessage(fmt.Sprintf(`{"Libp2p":"/ip4/127.0.0.1/tcp/%d"}`, 4000+i)))
	}
	dial, err := link.pairedDialAddress(address)
	if err != nil || len(dial.Addrs) != libp2pMaxHints {
		t.Fatalf("bounded dial = %v, %v", dial, err)
	}
	repeat, err := link.pairedDialAddress(dial)
	if err != nil || len(repeat.Addrs) != len(dial.Addrs) || !addressIncludes(repeat, dial) {
		t.Fatalf("repeat dial changed or duplicated candidates: %v, %v", repeat, err)
	}
	for _, relay := range []string{fixtureRelayTCP, fixtureRelayQUIC} {
		circuit := EndpointAddress{ID: address.ID, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"` + relay + `/p2p-circuit"}`)}}
		if !addressIncludes(dial, circuit) || addressIncludes(address, circuit) {
			t.Fatalf("circuit must be present only in the dial: %s", relay)
		}
	}
}
