//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"slices"
	"testing"
)

func TestAddressMergeRetainsSupportedVariants(t *testing.T) {
	t.Parallel()
	first := EndpointAddress{ID: protocol.NodeID{1}, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4003"}`)}}
	second := EndpointAddress{ID: first.ID, Addrs: []json.RawMessage{
		json.RawMessage(`{"Libp2p":"` + fixtureRelayQUIC + `/p2p-circuit"}`),
		json.RawMessage(`{"Relay":"https://relay.example/"}`),
		json.RawMessage(`{ "Libp2p": "/ip4/127.0.0.1/tcp/4003" }`),
		json.RawMessage(`{"Future":"retained"}`),
	}}
	merged := mergeAddress(first, second)
	if len(merged.Addrs) != 4 || !addressIncludes(merged, first) || addressIncludes(first, merged) {
		t.Fatalf("address union changed: %#v", merged)
	}
	selection := fixtureRelaySelection(fixtureRelayTCP)
	candidate, err := CandidateAddress(merged, selection)
	if err != nil || !addressIncludes(candidate, merged) || len(candidate.Addrs) != 5 {
		t.Fatalf("uncertain network candidate dropped old hints: %#v, %v", candidate, err)
	}
	selected := []string{fixtureRelayTCP}
	specs, err := parseLibp2pRelays(selected)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := pairingAddressOnNetwork(candidate, specs)
	if err != nil || filtered.ID != first.ID || len(filtered.Addrs) != 1 || string(filtered.Addrs[0]) != `{"Libp2p":"`+fixtureRelayTCP+`/p2p-circuit"}` {
		t.Fatalf("selected pairing hints: %#v, %v", filtered, err)
	}
	if _, err := pairingAddressOnNetwork(second, specs); err == nil {
		t.Fatal("selected relay pairing fell back to another relay or a direct address")
	}
	filtered, err = pairingAddressOnNetwork(candidate, nil)
	if err != nil || len(filtered.Addrs) != 1 || !addressIncludes(filtered, first) {
		t.Fatalf("direct pairing retained a relay: %#v, %v", filtered, err)
	}
}

func TestNetworkRelayURLsValidatesActiveSelection(t *testing.T) {
	ctx := t.Context()
	direct, err := NetworkRelayURLs(ctx, protocol.NetworkSelection{Kind: "direct"})
	if err != nil || direct == nil || len(direct) != 0 {
		t.Fatalf("direct selection = %#v, %v", direct, err)
	}
	if _, err := NetworkRelayURLs(ctx, protocol.NetworkSelection{Kind: "iroh"}); faultValue(err).Code != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("active Iroh selection = %v", err)
	}
	want := []string{fixtureRelayTCP, fixtureRelayQUIC}
	got, err := NetworkRelayURLs(ctx, protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{want[1], want[0]}}})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("custom selection = %#v, %v", got, err)
	}
	for _, relays := range [][]string{
		{}, {"http://relay.example"}, {"https://user:secret@relay.example"},
		{"https://relay.example/?token=x"}, {"https://relay.example/#secret"},
		{"/ip4/127.0.0.1/tcp/65536"}, {"/ip4/127.0.0.1/tcp/4001"},
		{fixtureRelayTCP + "/p2p-circuit"}, {fixtureRelayTCP, fixtureRelayTCP},
	} {
		invalid := protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: relays}}
		if _, err := NetworkRelayURLs(ctx, invalid); err == nil {
			t.Fatalf("invalid relay selection accepted: %#v", relays)
		}
	}
}

func TestCandidateCircuitRemainsDialableWithFullAddress(t *testing.T) {
	address := EndpointAddress{ID: protocol.NodeID{1}}
	for index := range libp2pMaxHints {
		address.Addrs = append(address.Addrs, json.RawMessage(fmt.Sprintf(`{"Libp2p":"/ip4/127.0.0.1/tcp/%d"}`, 4000+index)))
	}
	candidate, err := CandidateAddress(address, fixtureRelaySelection(fixtureRelayQUIC))
	if err != nil || !addressIncludes(candidate, address) {
		t.Fatalf("candidate lost original routes: %#v, %v", candidate, err)
	}
	dial, err := libp2pDialAddress(candidate)
	if err != nil || len(dial.Addrs) != libp2pMaxHints || string(dial.Addrs[0]) != `{"Libp2p":"`+fixtureRelayQUIC+`/p2p-circuit"}` {
		t.Fatalf("full address displaced the recovery circuit: %#v, %v", dial, err)
	}
}

type fixtureRelayEndpoint struct {
	peertransport.Endpoint
	set func(context.Context, []string) error
}

func (endpoint *fixtureRelayEndpoint) SetRelays(ctx context.Context, relays []string) error {
	return endpoint.set(ctx, relays)
}

func TestNetworkSelectionPublishesOnlyAfterReservation(t *testing.T) {
	link := newFixtureLink(t)
	custom := fixtureRelaySelection(fixtureRelayTCP)
	if err := link.SelectNetwork(t.Context(), custom); faultValue(err).Code != protocol.ErrorCodeInvalidRequest || link.NetworkSelection() != nil {
		t.Fatalf("local-only endpoint accepted a managed network: %v", err)
	}
	direct := protocol.NetworkSelection{Kind: "direct"}
	link.selection = &direct
	denied := &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "fixture denied reservation"}
	var outcome error = denied
	link.endpoint = &fixtureRelayEndpoint{set: func(_ context.Context, relays []string) error {
		if !slices.Equal(relays, []string{fixtureRelayTCP}) || link.NetworkSelection().Kind != "direct" {
			t.Fatalf("network changed before reservation: %v", relays)
		}
		return outcome
	}}
	if err := link.SelectNetwork(t.Context(), custom); !errors.Is(err, denied) || link.NetworkSelection().Kind != "direct" {
		t.Fatalf("failed reservation replaced the effective selection: %v", err)
	}
	outcome = nil
	if err := link.SelectNetwork(t.Context(), custom); err != nil || link.NetworkSelection().Kind != "custom" {
		t.Fatalf("verified reservation did not replace the effective selection: %v", err)
	}
}

func TestFailedLivenessCheckKeepsReplacementConnection(t *testing.T) {
	link := newFixtureLink(t)
	peer := protocol.NodeID{9}
	ctx, cancel := context.WithCancel(link.ctx)
	defer cancel()
	// The peer redialed while the check of its previous connection ran.
	checked := &libp2pConnection{}
	replacement := &libp2pConnection{}
	path := &livenessPath{}
	probe := &livenessProbe{connection: checked, stream: &libp2pStream{raw: &livenessStream{path: path}}, err: context.DeadlineExceeded}
	telemetry := &connectionTelemetry{changed: make(chan struct{}), done: make(chan struct{}), cancel: func() {}}
	slot := &outgoingSlot{ctx: ctx, cancel: cancel, dial: make(chan struct{}, 1), connection: replacement, telemetry: telemetry}
	link.outgoing[peer] = slot
	link.drop(peer, probe, "peer did not answer")
	if slot.connection != replacement || slot.telemetry != telemetry || path.closed {
		t.Fatal("a failed check dropped the connection that replaced the checked one")
	}
}
