//go:build !sailry_no_ocr && sailry_with_onnx && !sailry_no_onnx

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	ocr "github.com/sailry/sailry-harness/modules/ocr/desktop"
)

func appendOcr(modules []shell.Module) []shell.Module {
	return append(modules, ocr.Register)
}
