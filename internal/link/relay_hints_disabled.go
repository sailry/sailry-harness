//go:build sailry_no_remote

package link

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

func (*Link) inspectRelayHints(context.Context, protocol.NodeID, bool, *wire.Endpoint) {}
func (*Link) learnRelayHints(context.Context, protocol.NodeID, wire.Reply)             {}
func (*Link) learnRelayHintsLocked(context.Context, protocol.NodeID, wire.Reply)       {}
func currentDialHints(address, _ EndpointAddress) EndpointAddress                      { return address }
