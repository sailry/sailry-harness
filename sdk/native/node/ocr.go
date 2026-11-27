package node

import "context"

// OCRHost recognizes an authorized in-memory image or one page of a PDF with
// the Node's selected local OCR model. Use page zero for an image.
type OCRHost interface {
	RecognizePage(ctx context.Context, name string, data []byte, page int) (string, error)
}
