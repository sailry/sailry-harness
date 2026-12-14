package moduleapi

import "context"

// OCRRequest describes one page before its pixels are disclosed. ModuleID is
// set for an explicit module request. Page is zero for standalone images and
// one-based for PDFs. Background denotes knowledge ingestion, not a user action.
type OCRRequest struct {
	ModuleID   string
	Page       int
	Background bool
}

// OCRPageProvider replaces the built-in local recognizer. The host decodes
// images and rasterizes individual PDF pages without exposing paths, metadata,
// or other pages. Check authorization separately for every request, especially
// background scans. Never infer permission to upload from module installation.
// OCRRevision must change when recognition results could change (e.g. a new
// model or preprocessing configuration). It is part of the knowledge cache key.
type OCRPageProvider interface {
	OCRRevision() string
	AuthorizeOCR(context.Context, OCRRequest) error
	// ReadOCR receives packed RGB8 pixels in row order, valid for this call.
	ReadOCR(ctx context.Context, request OCRRequest, width, height int, rgb []byte) (string, error)
}
