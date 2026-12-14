package host

import "github.com/sailry/sailry-harness/internal/protocol"

func unavailable(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: message}
}

func unknown(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: message}
}

func invalid(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: message}
}
