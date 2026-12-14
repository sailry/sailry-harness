package link

import (
	"github.com/sailry/sailry-harness/internal/link/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type Local = contract.Local

func NewLocal(target, caller protocol.NodeID, handler Handler) *Local {
	return contract.NewLocal(target, caller, handler)
}
