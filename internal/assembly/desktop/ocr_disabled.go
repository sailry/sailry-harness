//go:build sailry_no_ocr || !sailry_with_onnx || sailry_no_onnx

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendOcr(modules []shell.Module) []shell.Module {
	return modules
}
