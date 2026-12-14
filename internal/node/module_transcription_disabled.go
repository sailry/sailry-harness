//go:build sailry_no_speech || !sailry_with_onnx || sailry_no_onnx

package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type speechRecognizerCache struct{}

func (*speechRecognizerCache) close() {}
func (nodeModuleHost) transcribeLocal(context.Context, []float32) (string, string, error) {
	return "", "", mediaFault(protocol.ErrorCodeUnavailable, "local speech recognition is unavailable in this build")
}
