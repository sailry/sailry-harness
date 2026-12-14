//go:build !sailry_no_ocr && (!sailry_with_onnx || sailry_no_onnx)

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func appendOcr(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, moduleapi.AIProviderModule("ocr", protocol.AIOCR))
}
