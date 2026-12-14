//go:build !sailry_with_decision || sailry_no_decision

package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func registerDecision(localmodels.Capabilities) {}

func (*Node) decide(context.Context, *protocol.DecisionRequest) (protocol.Output, error) {
	return protocol.Output{}, decisionUnavailable()
}
