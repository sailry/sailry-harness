//go:build sailry_no_remote

package link

import (
	"context"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const RemoteAvailable = false

var libp2pRevokedByPeer = errors.New("remote transport not compiled")

func Bind(context.Context, EndpointOptions) (*Link, error) { return nil, remoteUnavailable() }
func OpenController(context.Context, string, NetworkScope) (*Link, error) {
	return nil, remoteUnavailable()
}
func OpenControllerWithVersion(context.Context, string, NetworkScope, string) (*Link, error) {
	return nil, remoteUnavailable()
}
func (*Link) pairSelected(context.Context, string, []string, PairingRole) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func (*Link) NetworkSelection() *protocol.NetworkSelection { return nil }
func (*Link) SelectNetwork(context.Context, protocol.NetworkSelection) error {
	return remoteUnavailable()
}
func CandidateAddress(EndpointAddress, protocol.NetworkSelection) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func NetworkRelayURLs(context.Context, protocol.NetworkSelection) ([]string, error) {
	return nil, remoteUnavailable()
}
func ProbeRelay(context.Context, string) (time.Duration, error) { return 0, remoteUnavailable() }
func RelayInputAddress(string) string                           { return "" }
func ResolveNetworkSelection(context.Context, protocol.NetworkSelection, []protocol.NetworkPreset) (protocol.NetworkSelection, error) {
	return protocol.NetworkSelection{}, remoteUnavailable()
}
func (*Link) pairedDialAddress(EndpointAddress) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func libp2pDialAddress(EndpointAddress) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func relayInspectStream(contextStream) bool                                          { return false }
func (*Link) directListeners(contextStream, []string) EndpointAddress                { return EndpointAddress{} }
func (*Link) learnListenersLocked(context.Context, EndpointAddress)                  {}
func (*Link) watchConnectionLAN(context.Context, peertransport.Connection, []string) {}

type PairingClaim struct{}
type ShareSession struct{}

func (*Link) PairPIN(context.Context, string, string, *PairingClaim) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func (*Link) PairPINForRole(context.Context, string, string, *PairingClaim, PairingRole) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func (*Link) PairPINOnNetwork(context.Context, string, string, protocol.NetworkSelection, *PairingClaim) (EndpointAddress, error) {
	return EndpointAddress{}, remoteUnavailable()
}
func (*Link) Share(context.Context, string) (*ShareSession, error) { return nil, remoteUnavailable() }
func (*Link) ShareForRole(context.Context, string, PairingRole) (*ShareSession, error) {
	return nil, remoteUnavailable()
}
func (*ShareSession) Next(context.Context) (ShareState, error) {
	return ShareState{}, remoteUnavailable()
}
func (*ShareSession) Close() error { return nil }
