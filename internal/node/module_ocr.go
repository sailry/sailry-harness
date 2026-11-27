package node

import (
	"context"
	"strings"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/localmodels/ocr"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h nodeModuleHost) RecognizePage(ctx context.Context, name string, data []byte, page int) (string, error) {
	if !h.node.modules.HasModule("ocr") {
		return "", moduleUnavailable("ocr")
	}
	if len(data) > office.Limit || page < 0 || uint64(page) > uint64(^uint32(0)) {
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "invalid OCR source")
	}
	var parts []office.Part
	var err error
	switch {
	case office.IsPDF(name, data) && page > 0:
		parts = []office.Part{{Position: protocol.KnowledgePosition{Kind: "page", Data: protocol.KnowledgePositionPagePayload{Page: uint32(page)}}}}
		parts, err = h.node.scannedParts(ctx, data, parts, localmodels.Background)
	case ocr.Supported(name) && page == 0:
		parts, err = h.node.imageParts(ctx, data, localmodels.Background)
	default:
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "expected a raster image or a one-based PDF page")
	}
	if err != nil {
		return "", err
	}
	if len(parts) == 0 || strings.TrimSpace(parts[0].Text) == "" {
		return "", mediaFault(protocol.ErrorCodeUnavailable, "OCR produced no text. Check the selected OCR model and review this page.")
	}
	return parts[0].Text, nil
}
