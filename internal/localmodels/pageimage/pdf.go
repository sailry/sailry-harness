package pageimage

import (
	"context"
	"image"

	"github.com/sailry/sailry-harness/internal/pdfrender"
)

var ErrPageSize = pdfrender.ErrPageSize

type PDF struct{ *pdfrender.PDF }

func OpenPDF(ctx context.Context, data []byte) (*PDF, error) {
	doc, err := pdfrender.OpenPDF(ctx, data)
	if err != nil {
		return nil, err
	}
	return &PDF{doc}, nil
}

// Render rasterizes the page at a zero-based index on a white background,
// at twice its point size but with no side above 2000 pixels.
func (p *PDF) Render(index int) (*RGB, error) {
	var result *RGB
	err := p.WithPage(index, 2000, func(source image.Image) { result = FromImage(source) })
	return result, err
}
