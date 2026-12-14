package api

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

// OCRPageProvider allows one explicitly registered recognizer, including
// in builds without the bundled ONNX Runtime.
type OCRPageProvider = moduleapi.OCRPageProvider
type OCRRequest = moduleapi.OCRRequest

// OCRHost recognizes an authorized in-memory image or one page of a PDF with
// the Node's selected OCR provider. Use page zero for an image.
type OCRHost interface {
	RecognizePage(ctx context.Context, name string, data []byte, page int) (string, error)
}
