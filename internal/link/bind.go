//go:build !sailry_no_remote

package link

import (
	"context"
	"time"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const RemoteAvailable = true

func Bind(ctx context.Context, options EndpointOptions) (*Link, error) {
	scope := options.Scope
	var selection *protocol.NetworkSelection
	bind := scope.Bind
	if bind == "" && (scope.Internet || len(scope.Relays) != 0) {
		bind = ":0"
	}
	if len(scope.Relays) != 0 {
		selection = &protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: append([]string{}, scope.Relays...)}}
	} else if scope.Internet {
		selection = &protocol.NetworkSelection{Kind: "direct"}
	}
	var relays []string
	if selection != nil {
		var err error
		relays, err = NetworkRelayURLs(ctx, *selection)
		if err != nil {
			return nil, err
		}
	}
	if options.Peers == nil {
		return nil, invalidLink("peer storage is required")
	}
	peers, err := options.Peers.Directions(ctx)
	if err != nil {
		return nil, err
	}
	addresses, err := options.Peers.Addresses(ctx)
	if err != nil {
		return nil, err
	}
	endpoint, err := newLibp2pEndpoint(ctx, options.Identity.SecretKey(), bind, relays)
	if err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(ctx)
	link := &Link{
		nodeID: options.Identity.ID(), endpoint: endpoint, ctx: lifetime, cancel: cancel, handler: options.Handler,
		store: options.Peers, softwareVersion: options.SoftwareVersion, paired: options.Paired,
		trusted: map[protocol.NodeID]bool{}, directions: map[protocol.NodeID]PeerDirection{}, addresses: map[protocol.NodeID]EndpointAddress{},
		outgoing: map[protocol.NodeID]*outgoingSlot{}, incoming: map[peertransport.Connection]protocol.NodeID{},
		work: make(chan func(), maxTasks), now: time.Now, timeout: context.WithTimeout,
		selection: selection, ticks: connectionTicks,
	}
	if link.softwareVersion == "" {
		link.softwareVersion = CurrentProductVersion()
	}
	for _, peer := range peers {
		if !peer.Direction.Valid() || link.trusted[peer.ID] {
			cancel()
			_ = endpoint.Close()
			return nil, invalidLink("invalid stored peer direction")
		}
		link.trusted[peer.ID] = true
		link.directions[peer.ID] = peer.Direction
	}
	for _, address := range addresses {
		if link.trusted[address.ID] {
			link.addresses[address.ID] = cloneAddress(address)
		}
	}
	if err := link.SetName(options.Name); err != nil {
		cancel()
		_ = endpoint.Close()
		return nil, err
	}
	link.workers.Add(2)
	go link.drive()
	go link.driveWork()
	return link, nil
}

func OpenController(ctx context.Context, path string, scope NetworkScope) (*Link, error) {
	return OpenControllerWithVersion(ctx, path, scope, "")
}

func OpenControllerWithVersion(ctx context.Context, path string, scope NetworkScope, version string) (*Link, error) {
	identity, store, err := openControllerStore(path)
	if err != nil {
		return nil, err
	}
	link, err := Bind(ctx, EndpointOptions{Identity: identity, Scope: scope, Peers: store, SoftwareVersion: version})
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	link.controller = store
	return link, nil
}
