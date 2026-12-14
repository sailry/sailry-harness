package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/localmodels/pageimage"
	"github.com/sailry/sailry-harness/internal/node/knowledge/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

type ocrReader struct {
	custom    bool
	signature [32]byte
	read      func(context.Context, moduleapi.OCRRequest, *pageimage.RGB) (string, error)
}

// Resolve once per document. A provider error must never reroute the page.
func (node *Node) resolveOCR(ctx context.Context, request moduleapi.OCRRequest) (ocrReader, error) {
	p, owner, err := activeInferenceProvider[moduleapi.OCRPageProvider](node, "OCR")
	if err != nil {
		return ocrReader{}, err
	}
	if p == nil {
		if node.hasAICapability(protocol.AIOCR) {
			settings, err := node.inferenceSettings(ctx)
			if err != nil {
				return ocrReader{}, err
			}
			if b, ok := settings.Bindings[protocol.AIOCR]; ok {
				user, ok := store.UserFromContext(ctx)
				if !ok || user.State != "active" || request.Background && !b.AllowBackground {
					return ocrReader{}, mediaFault(protocol.ErrorCodeNotConfigured, "OCR is not enabled for this operation")
				}
				id, _ := json.Marshal([]any{"api-ocr", user.ID, b})
				return ocrReader{custom: true, signature: blake3.Sum256(id), read: func(ctx context.Context, r moduleapi.OCRRequest, src *pageimage.RGB) (string, error) {
					if err := ctx.Err(); err != nil {
						return "", err
					}
					if actor, ok := store.UserFromContext(ctx); !ok || actor.ID != user.ID {
						return "", permissionDenied()
					}
					out := image.NewRGBA(image.Rect(0, 0, src.W, src.H))
					for i, j := 0, 0; i < len(src.Pix); i, j = i+3, j+4 {
						copy(out.Pix[j:j+3], src.Pix[i:i+3])
						out.Pix[j+3] = 255
					}
					var buf bytes.Buffer
					if err := png.Encode(&buf, out); err != nil {
						return "", err
					}
					result, err := node.runAI(ctx, protocol.AIRequest{Capability: protocol.AIOCR, ExpectedRevision: &settings.Revision, Data: buf.Bytes(), MIME: "image/png"}, r.Background)
					return result.Text, err
				}}, nil
			}
		}
		lane := localmodels.Interactive
		if request.Background || request.ModuleID != "" {
			lane = localmodels.Background
		}
		return node.localOCRReader(ctx, lane)
	}
	if node.localModels != nil {
		settings := node.localModels.registry.Settings()
		if !localmodels.Choice(&settings, protocol.ModelsKindOcr).Enabled {
			return ocrReader{}, mediaFault(protocol.ErrorCodeNotConfigured, "OCR is disabled")
		}
	}
	rev := p.OCRRevision()
	if strings.TrimSpace(rev) == "" {
		return ocrReader{}, mediaFault(protocol.ErrorCodeInvalidRequest, "missing OCR provider revision")
	}
	return ocrReader{
		custom:    true,
		signature: blake3.Sum256([]byte("native-ocr\x00" + owner + "\x00" + rev)),
		read: func(ctx context.Context, r moduleapi.OCRRequest, image *pageimage.RGB) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := p.AuthorizeOCR(ctx, r); err != nil {
				return "", err
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			text, err := p.ReadOCR(ctx, r, image.W, image.H, image.Pix)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err != nil {
				return "", mediaFault(protocol.ErrorCodeUnavailable, "OCR provider failed")
			}
			if len(text) > office.Limit || !utf8.ValidString(text) {
				return "", mediaFault(protocol.ErrorCodeUnavailable, "invalid OCR result")
			}
			return text, nil
		},
	}, nil
}

func (node *Node) knowledgeOCR() *contract.OCR {
	if !features.OCR && !node.hasAICapability(protocol.AIOCR) {
		if p, _, err := activeInferenceProvider[moduleapi.OCRPageProvider](node, "OCR"); p == nil && err == nil {
			return nil
		}
	}
	return &contract.OCR{
		Signature: func(ctx context.Context) ([32]byte, error) {
			reader, err := node.resolveOCR(ctx, moduleapi.OCRRequest{Background: true})
			if notConfigured(err) {
				return [32]byte{}, nil
			}
			return reader.signature, err
		},
		Parts: func(ctx context.Context, name string, data []byte) ([]office.Part, error) {
			return node.documentParts(ctx, name, data, localmodels.Background)
		},
	}
}

func (node *Node) providesOCR() bool {
	for _, m := range node.modules.Modules {
		if provider, ok := m.(moduleapi.OCRProvider); ok && node.moduleActive(m) && provider.ProvidesOCR() {
			return true
		}
	}
	return false
}

func (h nodeModuleHost) RecognizePage(ctx context.Context, name string, data []byte, page int) (string, error) {
	if h.node == nil {
		return "", mediaFault(protocol.ErrorCodeUnavailable, "OCR host is unavailable")
	}
	provider, _, err := activeInferenceProvider[moduleapi.OCRPageProvider](h.node, "OCR")
	if err != nil {
		return "", err
	}
	if (provider != nil || h.node.hasAICapability(protocol.AIOCR)) && (h.moduleID == "" || !h.node.modules.HasModule(h.moduleID)) {
		return "", mediaFault(protocol.ErrorCodePermissionDenied, "OCR requires a registered caller")
	}
	if provider == nil && !h.node.providesOCR() && !h.node.hasAICapability(protocol.AIOCR) {
		return "", moduleUnavailable("ocr")
	}
	if len(data) > office.Limit || page < 0 || uint64(page) > uint64(^uint32(0)) {
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "invalid OCR source")
	}
	var parts []office.Part
	req := moduleapi.OCRRequest{ModuleID: h.moduleID}
	switch {
	case office.IsPDF(name, data) && page > 0:
		parts = []office.Part{{Position: protocol.KnowledgePosition{Kind: "page", Data: protocol.KnowledgePositionPagePayload{Page: uint32(page)}}}}
		parts, err = h.node.scannedParts(ctx, data, parts, req)
	case pageimage.Supported(name) && page == 0:
		parts, err = h.node.imageParts(ctx, data, req)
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

func ocrFailure(err error) error {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "OCR failed: " + err.Error()}
}

func ocrCancelled() error {
	return &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "OCR operation was cancelled"}
}

func notConfigured(err error) bool {
	var fault *protocol.Fault
	return errors.As(err, &fault) && fault.Code == protocol.ErrorCodeNotConfigured
}

// imageParts reads an image file as one page of recognized text.
func (node *Node) imageParts(ctx context.Context, data []byte, request moduleapi.OCRRequest) ([]office.Part, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !features.OCR && !node.hasAICapability(protocol.AIOCR) {
		if p, _, err := activeInferenceProvider[moduleapi.OCRPageProvider](node, "OCR"); p == nil && err == nil {
			return nil, mediaFault(protocol.ErrorCodeUnavailable, "OCR is unavailable in this build")
		}
	}
	image, err := pageimage.Decode(data)
	if errors.Is(err, pageimage.ErrImageSize) {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: err.Error()}
	}
	if err != nil {
		return nil, ocrFailure(err)
	}
	reader, err := node.resolveOCR(ctx, request)
	if err != nil {
		return nil, err
	}
	text, err := reader.read(ctx, request, image)
	if err != nil {
		return nil, err
	}
	return []office.Part{{Name: "Image", Text: text, Position: protocol.KnowledgePosition{Kind: "page", Data: protocol.KnowledgePositionPagePayload{Page: 1}}}}, nil
}

// scannedParts fills the pages of a PDF that have no text with recognized
// text. Without a configured OCR model the pages stay as extracted.
func (node *Node) scannedParts(ctx context.Context, data []byte, parts []office.Part, request moduleapi.OCRRequest) ([]office.Part, error) {
	blank := func(part office.Part) bool { return strings.TrimSpace(part.Text) == "" }
	scanned := false
	for _, part := range parts {
		scanned = scanned || blank(part)
	}
	if !scanned {
		return parts, nil
	}
	reader, err := node.resolveOCR(ctx, request)
	if notConfigured(err) {
		return parts, nil
	}
	if err != nil {
		return nil, err
	}
	document, err := pageimage.OpenPDF(ctx, data)
	if err != nil {
		return nil, ocrFailure(err)
	}
	defer document.Close()
	total := document.Pages()
	for index := range parts {
		if !blank(parts[index]) {
			continue
		}
		pageIdx := index
		if parts[index].Position.Kind == "page" {
			if payload, ok := parts[index].Position.Data.(protocol.KnowledgePositionPagePayload); ok && payload.Page > 0 {
				pageIdx = int(payload.Page - 1)
			}
		}
		if pageIdx < 0 || pageIdx >= total {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "PDF page count changed during extraction"}
		}
		if ctx.Err() != nil {
			return nil, ocrCancelled()
		}
		image, err := document.Render(pageIdx)
		if errors.Is(err, pageimage.ErrPageSize) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: err.Error()}
		}
		if err != nil {
			return nil, ocrFailure(err)
		}
		request.Page = pageIdx + 1
		text, err := reader.read(ctx, request, image)
		if !reader.custom && notConfigured(err) {
			return parts, nil
		}
		if err != nil {
			return nil, err
		}
		parts[index].Text = text
	}
	return parts, nil
}
