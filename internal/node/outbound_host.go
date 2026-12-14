package node

import (
	"context"
	"net"
	"net/netip"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Destination checks are shared by market sources and the connector client.
func isDeniedConnectorAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	return ip.Is4() && ip.As4()[0] == 0
}

func validateConnectorTargetHost(ctx context.Context, host string) ([]netip.Addr, error) {
	trimmed := strings.Trim(host, "[]")
	if ip, err := netip.ParseAddr(trimmed); err == nil {
		if isDeniedConnectorAddr(ip) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP destination address is not permitted"}
		}
		return []netip.Addr{ip.Unmap()}, nil
	}
	lower := strings.ToLower(trimmed)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP destination address is not permitted"}
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", trimmed)
	if err != nil || len(addrs) == 0 {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP hostname could not be resolved"}
	}
	for _, addr := range addrs {
		if isDeniedConnectorAddr(addr) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP destination address is not permitted"}
		}
	}
	return addrs, nil
}
