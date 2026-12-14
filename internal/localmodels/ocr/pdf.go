package ocr

import (
	"context"

	"github.com/sailry/sailry-harness/internal/localmodels/pageimage"
)

type PDF = pageimage.PDF

var ErrPageSize = pageimage.ErrPageSize

func OpenPDF(ctx context.Context, data []byte) (*PDF, error) { return pageimage.OpenPDF(ctx, data) }
