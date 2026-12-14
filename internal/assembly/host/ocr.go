//go:build !sailry_no_ocr && sailry_with_onnx && !sailry_no_onnx

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	ocrnode "github.com/sailry/sailry-harness/modules/ocr/node"
)

func appendOcr(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, ocrnode.Module())
}
