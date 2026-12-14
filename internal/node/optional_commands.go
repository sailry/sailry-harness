package node

import "github.com/sailry/sailry-harness/internal/protocol"

func computerUnavailable() *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "computer use is unavailable in this build"}
}
func browserUnavailable() *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "browser automation is unavailable in this build"}
}
