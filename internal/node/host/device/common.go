// Package device samples local system resources and controls listed processes.
package device

import (
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func clone[T any](value T) T {
	body, _ := json.Marshal(value)
	var result T
	_ = json.Unmarshal(body, &result)
	return result
}

func unavailable(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: message}
}
