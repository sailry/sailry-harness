package link

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// RelayStatus describes the current local selection, not proposed settings
// or a connectivity probe. Registered counts the circuits eligible for Address.
type RelayStatus struct {
	Relays     []string
	Registered int
}

// AdvertisesRelay checks a Node's published Address, never a dial candidate
// assembled from configuration. One matching live circuit is sufficient.
func AdvertisesRelay(address EndpointAddress, selected protocol.NetworkSelection) bool {
	relays, err := NetworkRelayURLs(context.Background(), selected)
	if err != nil || len(relays) == 0 {
		return false
	}
	for _, hint := range address.Addrs {
		var value struct{ Libp2p string }
		if json.Unmarshal(hint, &value) == nil {
			for _, relay := range relays {
				if value.Libp2p == relay+"/p2p-circuit" {
					return true
				}
			}
		}
	}
	return false
}

// WatchRelayStatus reports the local relay snapshot and subsequent changes
// until the owner or Link closes. A direct-only transport has no status.
func (link *Link) WatchRelayStatus(ctx context.Context, report func(RelayStatus)) {
	if report == nil {
		return
	}
	if endpoint, ok := link.endpoint.(interface {
		watchRelayStatus(context.Context, func(RelayStatus))
	}); ok {
		endpoint.watchRelayStatus(ctx, report)
	}
}
