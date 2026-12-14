//go:build sailry_no_ocr || !sailry_with_onnx || sailry_no_onnx

package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func registerOCR(localmodels.Capabilities) {}
func (*Node) localOCRReader(context.Context, localmodels.Lane) (ocrReader, error) {
	return ocrReader{}, mediaFault(protocol.ErrorCodeNotConfigured, "local OCR is unavailable in this build")
}
