//go:build !sailry_no_remote

package link

import (
	"context"
	"errors"
	"slices"
	"time"

	ma "github.com/multiformats/go-multiaddr"
	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

func (link *Link) pairSelected(ctx context.Context, encoded string, relays []string, expected PairingRole) (EndpointAddress, error) {
	ticket, err := decodePairingTicket(encoded, link.nodeID)
	if err != nil {
		return EndpointAddress{}, err
	}
	if ticket.Role != expected {
		return EndpointAddress{}, ticket.Role.mismatch()
	}
	if (expected != PairingRemote) != (link.handler != nil) {
		return EndpointAddress{}, pairingRejected()
	}
	var selected []libp2pRelaySpec
	if relays != nil {
		selected, err = parseLibp2pRelays(relays)
		if err != nil {
			return EndpointAddress{}, err
		}
		ticket.Address, err = pairingAddressOnNetwork(ticket.Address, selected)
		if err != nil {
			return EndpointAddress{}, err
		}
	}
	dialAddress, err := libp2pDialAddress(ticket.Address)
	if err != nil {
		return EndpointAddress{}, err
	}
	address, err := link.Address(ctx)
	if err != nil {
		return EndpointAddress{}, err
	}
	connection, err := link.dialPairing(ctx, dialAddress, selected)
	if err != nil {
		return EndpointAddress{}, linkNetwork(err)
	}
	defer connection.Close(0, "pairing finished")
	scoped, cancel := link.operation(ctx, true)
	info, err := connection.Info(scoped)
	cancel()
	if err != nil || info.RemoteID != ticket.Address.ID || info.ALPN != wire.PairALPN {
		return EndpointAddress{}, pairingRejected()
	}
	scoped, cancel = link.operation(ctx, true)
	stream, err := connection.OpenBi(scoped)
	cancel()
	if err != nil {
		return EndpointAddress{}, linkNetwork(err)
	}
	defer stream.Close()
	if relays != nil {
		// Check the actual stream before sending the invitation token.
		opened, ok := stream.(*libp2pStream)
		if !ok || !matchesPairingNetwork(opened.raw.Conn().RemoteMultiaddr(), selected) {
			return EndpointAddress{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "the opened pairing path does not match the selected network"}
		}
	}
	link.cancelHostRemoval(ticket.Address.ID)
	hasNode := link.handler != nil
	if err := link.writeFrame(ctx, stream, pairingClaim{Role: expected, Token: ticket.Token, Address: address, HasNode: &hasNode}); err != nil {
		return EndpointAddress{}, err
	}
	var accepted pairingResult
	if err := link.readFrame(ctx, stream, &accepted, false); err != nil {
		return ticket.Address, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "the pairing response was not received; retry the same invitation"}
	}
	if accepted.Fault != nil {
		if accepted.Fault.Code == protocol.ErrorCodeOutcomeUnknown {
			return ticket.Address, accepted.Fault
		}
		return EndpointAddress{}, accepted.Fault
	}
	if accepted.HasNode == nil || !*accepted.HasNode {
		return EndpointAddress{}, pairingRejected()
	}
	_, direction := expected.directions()
	scope := InvitationScope{Kind: protocol.InvitationOtherUser}
	if accepted.HasNode == nil && accepted.MyDevice {
		scope.Kind = protocol.InvitationMyDevice
	}
	save, release := link.operation(context.WithoutCancel(ctx), true)
	scope.ConfigurationSync = expected != PairingRemote
	err = link.savePairing(save, ticket.Address, direction, scope, accepted.HasNode)
	release()
	if err != nil {
		// Closing an unfinished send stream resets it. The sharer keeps the
		// invitation available to this authenticated claimant until it expires.
		return ticket.Address, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "the host accepted the pairing but the local pairing could not be confirmed; retry the same invitation"}
	}
	// The write half closes only after both ends have confirmed their
	// records. Older sharers still accept the original claim frame.
	if stream.CloseWrite() == nil {
		scoped, cancel := link.operation(ctx, true)
		_, _ = stream.WaitStopped(scoped)
		cancel()
	}
	if link.paired != nil {
		link.paired(ticket.Address.ID)
	}
	return ticket.Address, nil
}

// A route can disappear between PIN redemption and the first dial. Retry
// just the transport once inside the original dial budget, never redemption,
// identity/path validation or a stream that may already have sent a claim.
func (link *Link) dialPairing(ctx context.Context, address EndpointAddress, selected []libp2pRelaySpec) (peertransport.Connection, error) {
	dial, cancel := link.operation(ctx, true)
	defer cancel()
	started := time.Now()
	for attempt := 0; ; attempt++ {
		if err := dial.Err(); err != nil {
			return nil, err
		}
		var conn peertransport.Connection
		var err error
		if endpoint, ok := link.endpoint.(*libp2pEndpoint); ok && selected != nil {
			conn, err = endpoint.connect(dial, address, wire.PairALPN, selected)
		} else {
			conn, err = link.endpoint.Connect(dial, address, wire.PairALPN)
		}
		if err == nil {
			return conn, nil
		}
		var fault *protocol.Fault
		if errors.As(err, &fault) || errors.Is(err, context.Canceled) {
			return nil, err
		}
		if attempt != 0 || dial.Err() != nil || !pairingNetworkRetryable(err) {
			var outage linkOutage
			outage.failed(ctx, "pairing", "dial", linkFailureReason(err), started)
			return nil, err
		}
		waiting, release := link.timeoutContext(dial, pairingRetryDelay)
		<-waiting.Done()
		release()
	}
}

func pairingAddressOnNetwork(address EndpointAddress, selected []libp2pRelaySpec) (EndpointAddress, error) {
	address, err := libp2pDialAddress(address)
	if err != nil {
		return EndpointAddress{}, err
	}
	info, err := libp2pAddressInfo(address)
	if err != nil {
		return EndpointAddress{}, err
	}
	filtered := EndpointAddress{ID: address.ID}
	for index, route := range info.Addrs {
		if matchesPairingNetwork(route, selected) {
			filtered.Addrs = append(filtered.Addrs, address.Addrs[index])
		}
	}
	if len(filtered.Addrs) == 0 {
		if len(selected) == 0 {
			return EndpointAddress{}, invalidLink("pairing invitation does not advertise a direct Libp2p address")
		}
		return EndpointAddress{}, invalidLink("pairing invitation does not advertise a selected Libp2p relay")
	}
	return filtered, nil
}

func matchesPairingNetwork(route ma.Multiaddr, selected []libp2pRelaySpec) bool {
	if len(selected) == 0 {
		return libp2pDirectAddr(route, false)
	}
	id, circuit := libp2pCircuitRelay(route)
	return circuit && slices.ContainsFunc(selected, func(relay libp2pRelaySpec) bool { return id == relay.info.ID })
}
