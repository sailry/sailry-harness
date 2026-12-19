package fileview

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/pdfrender"
)

const (
	pdfPreviewPages = 8
	pdfPreviewEdge  = 1200
	// DocumentLimit is the maximum size loaded for rich document previews (64 MiB).
	DocumentLimit = viewapi.RichDocumentLimit
)

// IsRichDocument reports whether name is a rich document format handled by
// the embedded document previewer (PDF, Office, OFD, eBook, email, mindmap,
// etc.; excludes media, images, HTML, Markdown, and source code).
func IsRichDocument(name string) bool {
	return viewapi.IsRichDocument(name)
}

type Document struct {
	sections []office.Part
	pages    []*ui.Bitmap
	partial  bool
}

func ReadDocument(ctx context.Context, name string, data []byte) (Document, error) {
	var document Document
	if strings.HasSuffix(strings.ToLower(name), ".pdf") {
		pdf, err := pdfrender.OpenPDF(ctx, data)
		if err != nil {
			return Document{}, err
		}
		defer pdf.Close()
		if pdf.Pages() == 0 {
			return Document{}, fmt.Errorf("PDF has no pages")
		}
		document.partial = pdf.Pages() > pdfPreviewPages
		for index := range min(pdf.Pages(), pdfPreviewPages) {
			if err := ctx.Err(); err != nil {
				return Document{}, err
			}
			page, err := pdf.RenderImage(index, pdfPreviewEdge)
			if err != nil {
				return Document{}, err
			}
			document.pages = append(document.pages, ui.NewBitmap(page))
		}
		return document, nil
	}
	parts, err := office.Parts(name, data)
	if err != nil {
		return Document{}, err
	}
	budget := Limit
	for index, part := range parts {
		if index == 128 || budget == 0 {
			document.partial = true
			break
		}
		if end := min(len(part.Text), office.TextLimit, budget); end < len(part.Text) {
			for end > 0 && !utf8.RuneStart(part.Text[end]) {
				end--
			}
			part.Text = strings.Clone(part.Text[:end])
			document.partial = true
		}
		budget -= len(part.Text)
		document.sections = append(document.sections, part)
	}
	return document, nil
}
